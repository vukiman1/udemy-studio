package transcode

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	requestLifetime       = 10 * time.Minute
	requestSilence        = 30 * time.Second
	sessionLifetime       = 30 * time.Minute
	maxHostTextLength     = 64
	maxWaitingRequests    = 3
	maxRequestsPerAddress = 10
	maxRecentRequests     = 60
)

var (
	ErrRequestGone     = errors.New("the machine is no longer waiting; run the command on it again")
	ErrRequestsOff     = errors.New("new machines are turned off in Studio")
	ErrTooManyRequests = errors.New("too many machines are waiting; try again in a few minutes")
)

type ConnectionState string

const (
	ConnectionWaiting  ConnectionState = "waiting"
	ConnectionApproved ConnectionState = "approved"
	ConnectionRejected ConnectionState = "rejected"
)

type MachineHost struct {
	Name        string
	OS          string
	CPU         string
	Cores       int
	MemoryBytes int64
}

type HostUse struct {
	CPUPercent      *float64
	FreeMemoryBytes *int64
}

type ConnectionRequest struct {
	ID          string
	Host        MachineHost
	Use         HostUse
	RequestedAt time.Time
	KnownAs     string
}

type connection struct {
	request    ConnectionRequest
	expiresAt  time.Time
	isRejected bool
}

func (attempt *connection) isWaiting(now time.Time) bool {
	return !attempt.isRejected && now.Before(attempt.expiresAt)
}

func (attempt *connection) heardFrom(now time.Time) {
	attempt.expiresAt = now.Add(requestSilence)
	if deadline := attempt.request.RequestedAt.Add(requestLifetime); attempt.expiresAt.After(deadline) {
		attempt.expiresAt = deadline
	}
}

func (service *Service) AcceptsRequests(ctx context.Context) (bool, error) {
	return service.deps.Machines.AcceptsRequests(ctx)
}

func (service *Service) SetAcceptsRequests(ctx context.Context, accepts bool) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if err := service.deps.Machines.SetAcceptsRequests(ctx, accepts); err != nil {
		return err
	}
	if !accepts {
		clear(service.connections)
	}
	return nil
}

func (service *Service) Requests(ctx context.Context) ([]ConnectionRequest, error) {
	machines, err := service.deps.Machines.List(ctx)
	if err != nil {
		return nil, err
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	var waiting []ConnectionRequest
	for _, attempt := range service.connections {
		if attempt.isWaiting(now) {
			request := attempt.request
			request.KnownAs = knownAs(machines, request.Host)
			waiting = append(waiting, request)
		}
	}
	slices.SortFunc(waiting, func(a, b ConnectionRequest) int {
		return cmp.Or(a.RequestedAt.Compare(b.RequestedAt), cmp.Compare(a.ID, b.ID))
	})
	return waiting, nil
}

func knownAs(machines []Machine, host MachineHost) string {
	var known Machine
	for _, machine := range machines {
		if isSameComputer(machine, host) && (known.Name == "" || machine.LastSeen.After(known.LastSeen)) {
			known = machine
		}
	}
	return known.Name
}

func isSameComputer(machine Machine, host MachineHost) bool {
	if machine.Host.Name == "" {
		return strings.EqualFold(machine.Name, host.Name)
	}
	return strings.EqualFold(machine.Host.Name, host.Name) && machine.Host.CPU == host.CPU && machine.Host.Cores == host.Cores
}

func (service *Service) RequestConnection(ctx context.Context, host MachineHost, use HostUse, address string) (string, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	accepts, err := service.AcceptsRequests(ctx)
	if err != nil {
		return "", err
	}
	if !accepts {
		return "", ErrRequestsOff
	}
	now := service.now()
	if !service.hasRoomFor(address, now) {
		return "", ErrTooManyRequests
	}
	token := rand.Text()
	attempt := &connection{request: ConnectionRequest{
		ID: rand.Text(), RequestedAt: now, Use: use,
		Host: MachineHost{
			Name: hostText(host.Name), OS: hostText(host.OS), CPU: hostText(host.CPU),
			Cores: max(0, host.Cores), MemoryBytes: max(0, host.MemoryBytes),
		},
	}}
	attempt.heardFrom(now)
	service.connections[tokenHash(token)] = attempt
	service.askedFrom[address] = append(service.askedFrom[address], now)
	service.deps.Logger.Info("a machine asks to be let in", "host", attempt.request.Host.Name)
	return token, nil
}

func (service *Service) hasRoomFor(address string, now time.Time) bool {
	maps.DeleteFunc(service.connections, func(_ string, attempt *connection) bool { return !now.Before(attempt.expiresAt) })
	asked := 0
	for asking, times := range service.askedFrom {
		recent := slices.DeleteFunc(times, func(at time.Time) bool { return now.Sub(at) >= requestLifetime })
		if len(recent) == 0 {
			delete(service.askedFrom, asking)
		} else {
			service.askedFrom[asking] = recent
			asked += len(recent)
		}
	}
	waiting := 0
	for _, attempt := range service.connections {
		if attempt.isWaiting(now) {
			waiting++
		}
	}
	return waiting < maxWaitingRequests && asked < maxRecentRequests && len(service.askedFrom[address]) < maxRequestsPerAddress
}

func (service *Service) ConnectionState(ctx context.Context, token string) (ConnectionState, string, error) {
	if state, found := service.requestState(token); found {
		return state, "", nil
	}
	machine, err := service.Authenticate(ctx, token)
	if err != nil {
		return "", "", err
	}
	return ConnectionApproved, machine.Name, nil
}

func (service *Service) requestState(token string) (ConnectionState, bool) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	attempt, ok := service.connections[tokenHash(token)]
	if !ok || !now.Before(attempt.expiresAt) {
		return "", false
	}
	if attempt.isRejected {
		return ConnectionRejected, true
	}
	attempt.heardFrom(now)
	return ConnectionWaiting, true
}

func (service *Service) ApproveRequest(ctx context.Context, requestID, name string) error {
	name, err := machineName(name)
	if err != nil {
		return err
	}
	now := service.now()
	before, err := service.startSession(ctx, requestID, name, now)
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

func (service *Service) startSession(ctx context.Context, requestID, name string, now time.Time) (Machine, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	hash, attempt := service.waitingRequest(requestID, now)
	if attempt == nil {
		return Machine{}, ErrRequestGone
	}
	machine, err := service.findOrAddMachine(ctx, name)
	if err != nil {
		return Machine{}, err
	}
	started, err := service.deps.Machines.StartSession(ctx, machine.ID, hash, attempt.request.Host, now)
	if err != nil {
		return Machine{}, err
	}
	if !started {
		return Machine{}, fmt.Errorf("%w: %s", ErrMachineNotFound, machine.ID)
	}
	delete(service.connections, hash)
	return machine, nil
}

func (service *Service) findOrAddMachine(ctx context.Context, name string) (Machine, error) {
	if _, err := service.deps.Machines.Add(ctx, rand.Text(), name); err != nil {
		return Machine{}, err
	}
	machine, found, err := service.deps.Machines.FindByName(ctx, name)
	if err != nil {
		return Machine{}, err
	}
	if !found {
		return Machine{}, fmt.Errorf("%w: %s", ErrMachineNotFound, name)
	}
	return machine, nil
}

func (service *Service) RejectRequest(ctx context.Context, requestID string) error {
	now := service.now()
	host, err := service.markRejected(requestID, now)
	if err != nil {
		return err
	}
	machines, err := service.deps.Machines.List(ctx)
	if err != nil {
		return err
	}
	if name := knownAs(machines, host); name != "" {
		service.recordEvent(ctx, MachineEvent{Worker: name, At: now, Kind: MachineRejected})
	}
	return nil
}

func (service *Service) markRejected(requestID string, now time.Time) (MachineHost, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	_, attempt := service.waitingRequest(requestID, now)
	if attempt == nil {
		return MachineHost{}, ErrRequestGone
	}
	attempt.isRejected = true
	attempt.expiresAt = now.Add(requestSilence)
	return attempt.request.Host, nil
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
	hash := tokenHash(token)
	_, ok := service.connections[hash]
	delete(service.connections, hash)
	return ok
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

func (service *Service) waitingRequest(requestID string, now time.Time) (string, *connection) {
	for hash, attempt := range service.connections {
		if attempt.isWaiting(now) && attempt.request.ID == requestID {
			return hash, attempt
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
