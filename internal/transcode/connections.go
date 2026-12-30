package transcode

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	CommandLifetime   = 10 * time.Minute
	requestLifetime   = 30 * time.Second
	sessionLifetime   = 30 * time.Minute
	maxHostTextLength = 64
)

var ErrRequestGone = errors.New("the machine is no longer waiting; run a new command on it")

type CommandState string

const (
	CommandUnused  CommandState = "unused"
	CommandExpired CommandState = "expired"
)

type ConnectionState string

const (
	ConnectionWaiting  ConnectionState = "waiting"
	ConnectionApproved ConnectionState = "approved"
	ConnectionRejected ConnectionState = "rejected"
)

type MachineHost struct {
	Name  string
	OS    string
	Cores int
}

type ConnectionRequest struct {
	ID          string
	Host        MachineHost
	RequestedAt time.Time
}

type connection struct {
	tokenHash  string
	expiresAt  time.Time
	request    *ConnectionRequest
	isRejected bool
}

func (attempt *connection) isWaiting(now time.Time) bool {
	return attempt.request != nil && !attempt.isRejected && now.Before(attempt.expiresAt)
}

func (attempt *connection) shown(now time.Time) (CommandState, *ConnectionRequest) {
	switch {
	case attempt.isWaiting(now):
		request := *attempt.request
		return "", &request
	case attempt.request != nil:
		return "", nil
	case now.Before(attempt.expiresAt):
		return CommandUnused, nil
	default:
		return CommandExpired, nil
	}
}

func (service *Service) NewCommand(ctx context.Context, id string) (string, error) {
	if _, err := service.machine(ctx, id); err != nil {
		return "", err
	}
	token := rand.Text()
	service.mutex.Lock()
	defer service.mutex.Unlock()
	service.connections[id] = &connection{tokenHash: tokenHash(token), expiresAt: service.now().Add(CommandLifetime)}
	return token, nil
}

func (service *Service) RequestConnection(ctx context.Context, setupToken string, host MachineHost) (Machine, string, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	id, attempt := service.connectionByToken(setupToken)
	if attempt == nil || attempt.request != nil || !now.Before(attempt.expiresAt) {
		return Machine{}, "", ErrBadToken
	}
	machine, err := service.machine(ctx, id)
	if err != nil {
		return Machine{}, "", err
	}
	token := rand.Text()
	attempt.tokenHash = tokenHash(token)
	attempt.expiresAt = now.Add(requestLifetime)
	attempt.request = &ConnectionRequest{
		ID: rand.Text(), RequestedAt: now,
		Host: MachineHost{Name: hostText(host.Name), OS: hostText(host.OS), Cores: max(0, host.Cores)},
	}
	service.deps.Logger.Info("a machine asks to be let in", "machine", machine.Name, "host", attempt.request.Host.Name)
	return machine, token, nil
}

func (service *Service) ConnectionState(ctx context.Context, token string) (ConnectionState, error) {
	if state, found := service.requestState(token); found {
		return state, nil
	}
	if _, err := service.Authenticate(ctx, token); err != nil {
		return "", err
	}
	return ConnectionApproved, nil
}

func (service *Service) requestState(token string) (ConnectionState, bool) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	_, attempt := service.connectionByToken(token)
	if attempt == nil || attempt.request == nil || !now.Before(attempt.expiresAt) {
		return "", false
	}
	if attempt.isRejected {
		return ConnectionRejected, true
	}
	attempt.expiresAt = now.Add(requestLifetime)
	return ConnectionWaiting, true
}

func (service *Service) ApproveRequest(ctx context.Context, requestID string) error {
	now := service.now()
	before, err := service.startSession(ctx, requestID, now)
	if err != nil {
		return err
	}
	if before.HasSession {
		if err := service.takeBack(ctx, before.Name); err != nil {
			service.deps.Logger.Warn("videos of the ended session are left until their leases expire", "machine", before.Name, "err", err)
		}
		service.recordEvent(ctx, MachineEvent{Worker: before.Name, At: before.LastSeen, Kind: MachineDisconnected})
	}
	service.recordEvent(ctx, MachineEvent{Worker: before.Name, At: now, Kind: MachineConnected})
	return nil
}

func (service *Service) startSession(ctx context.Context, requestID string, now time.Time) (Machine, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	id, attempt := service.waitingRequest(requestID, now)
	if attempt == nil {
		return Machine{}, ErrRequestGone
	}
	machine, err := service.machine(ctx, id)
	if err != nil {
		return Machine{}, err
	}
	started, err := service.deps.Machines.StartSession(ctx, id, attempt.tokenHash, now)
	if err != nil {
		return Machine{}, err
	}
	if !started {
		return Machine{}, fmt.Errorf("%w: %s", ErrMachineNotFound, id)
	}
	delete(service.connections, id)
	return machine, nil
}

func (service *Service) RejectRequest(ctx context.Context, requestID string) error {
	now := service.now()
	id, err := service.markRejected(requestID, now)
	if err != nil {
		return err
	}
	machine, err := service.machine(ctx, id)
	if err != nil {
		return err
	}
	service.recordEvent(ctx, MachineEvent{Worker: machine.Name, At: now, Kind: MachineRejected})
	return nil
}

func (service *Service) markRejected(requestID string, now time.Time) (string, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	id, attempt := service.waitingRequest(requestID, now)
	if attempt == nil {
		return "", ErrRequestGone
	}
	attempt.isRejected = true
	attempt.expiresAt = now.Add(requestLifetime)
	return id, nil
}

func (service *Service) EndSession(ctx context.Context, token string) error {
	if service.withdrawRequest(token) {
		return nil
	}
	machine, err := service.Authenticate(ctx, token)
	if errors.Is(err, ErrBadToken) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := service.deps.Machines.EndSession(ctx, tokenHash(token)); err != nil {
		return err
	}
	service.recordEvent(ctx, MachineEvent{Worker: machine.Name, At: service.now(), Kind: MachineDisconnected})
	return service.takeBack(ctx, machine.Name)
}

func (service *Service) withdrawRequest(token string) bool {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	id, attempt := service.connectionByToken(token)
	if attempt == nil || attempt.request == nil {
		return false
	}
	delete(service.connections, id)
	return true
}

func (service *Service) Authenticate(ctx context.Context, token string) (Machine, error) {
	if token == "" {
		return Machine{}, ErrBadToken
	}
	machine, found, err := service.deps.Machines.FindByToken(ctx, tokenHash(token))
	if err != nil {
		return Machine{}, err
	}
	if !found || service.now().Sub(machine.LastSeen) >= sessionLifetime {
		return Machine{}, ErrBadToken
	}
	return machine, nil
}

func (service *Service) connectionByToken(token string) (string, *connection) {
	hash := tokenHash(token)
	for id, attempt := range service.connections {
		if attempt.tokenHash == hash {
			return id, attempt
		}
	}
	return "", nil
}

func (service *Service) waitingRequest(requestID string, now time.Time) (string, *connection) {
	for id, attempt := range service.connections {
		if attempt.isWaiting(now) && attempt.request.ID == requestID {
			return id, attempt
		}
	}
	return "", nil
}

func hostText(text string) string {
	line := strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, strings.ToValidUTF8(text, ""))
	characters := []rune(strings.TrimSpace(line))
	return string(characters[:min(len(characters), maxHostTextLength)])
}
