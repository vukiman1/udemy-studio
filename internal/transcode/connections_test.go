package transcode

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
)

var laptopHost = MachineHost{Name: "Ans-Laptop", OS: "darwin", Cores: 10}

func connect(t *testing.T, service *Service, name string) (Machine, string) {
	t.Helper()
	if _, err := service.AddMachine(t.Context(), name); err != nil && !errors.Is(err, ErrMachineExists) {
		t.Fatalf("AddMachine(%q): %v", name, err)
	}
	machine, _, err := service.deps.Machines.FindByName(t.Context(), strings.TrimSpace(name))
	if err != nil {
		t.Fatalf("FindByName(%q): %v", name, err)
	}
	token := requestConnection(t, service, machine.ID)
	if err := service.ApproveRequest(t.Context(), waitingMachine(t, service, machine.ID).Request.ID); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	return machine, token
}

func requestConnection(t *testing.T, service *Service, machineID string) string {
	t.Helper()
	command, err := service.NewCommand(t.Context(), machineID)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	_, token, err := service.RequestConnection(t.Context(), command, laptopHost)
	if err != nil {
		t.Fatalf("RequestConnection: %v", err)
	}
	return token
}

func waitingMachine(t *testing.T, service *Service, machineID string) MachineStatus {
	t.Helper()
	status := machineStatus(t, service, machineID)
	if status.Request == nil {
		t.Fatalf("machine = %+v; want it waiting to be let in", status)
	}
	return status
}

func machineStatus(t *testing.T, service *Service, machineID string) MachineStatus {
	t.Helper()
	machines, err := service.Machines(t.Context())
	if err != nil {
		t.Fatalf("Machines: %v", err)
	}
	index := slices.IndexFunc(machines, func(status MachineStatus) bool { return status.ID == machineID })
	if index < 0 {
		t.Fatalf("machine %s is not listed", machineID)
	}
	return machines[index]
}

func newClockedService(t *testing.T) (*Service, Machine, *time.Time) {
	t.Helper()
	now := time.Now()
	leases := newFakeLeases()
	catalog, err := library.NewCatalog(fstest.MapFS{})
	if err != nil {
		t.Fatalf("NewCatalog: %v", err)
	}
	service := NewService(Deps{
		Catalog: catalog, Machines: newFakeMachines(), Leases: leases, History: leases, Events: &fakeEvents{},
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now },
	})
	machine, err := service.AddMachine(t.Context(), helper)
	if err != nil {
		t.Fatalf("AddMachine: %v", err)
	}
	return service, machine, &now
}

func wantState(t *testing.T, service *Service, token string, want ConnectionState) {
	t.Helper()
	if state, err := service.ConnectionState(t.Context(), token); err != nil || state != want {
		t.Errorf("ConnectionState = %q, %v; want %q", state, err, want)
	}
}

func wantLockedOut(t *testing.T, service *Service, token string) {
	t.Helper()
	if _, err := service.Authenticate(t.Context(), token); !errors.Is(err, ErrBadToken) {
		t.Errorf("Authenticate = %v; want ErrBadToken", err)
	}
}

func TestAMachineIsLetInOnlyOnceApproved(t *testing.T) {
	service, machine, _ := newClockedService(t)
	command, err := service.NewCommand(t.Context(), machine.ID)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	if status := machineStatus(t, service, machine.ID); status.Command != CommandUnused {
		t.Errorf("machine = %+v; want its command unused", status)
	}
	_, token, err := service.RequestConnection(t.Context(), command, laptopHost)
	if err != nil {
		t.Fatalf("RequestConnection: %v", err)
	}
	if _, _, err := service.RequestConnection(t.Context(), command, laptopHost); !errors.Is(err, ErrBadToken) {
		t.Errorf("the same command run again = %v; want ErrBadToken", err)
	}
	wantState(t, service, token, ConnectionWaiting)
	wantLockedOut(t, service, token)
	wantLockedOut(t, service, command)
	status := waitingMachine(t, service, machine.ID)
	if status.Request.Host != laptopHost || status.IsOnline || status.Command != "" {
		t.Errorf("waiting machine = %+v; want the computer that asks, not online", status)
	}

	if err := service.ApproveRequest(t.Context(), status.Request.ID); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	wantState(t, service, token, ConnectionApproved)
	if found, err := service.Authenticate(t.Context(), token); err != nil || found.ID != machine.ID {
		t.Errorf("Authenticate = %+v, %v; want the machine", found, err)
	}
	wantLockedOut(t, service, command)
	if err := service.ApproveRequest(t.Context(), status.Request.ID); !errors.Is(err, ErrRequestGone) {
		t.Errorf("approving it again = %v; want ErrRequestGone", err)
	}
	if status := machineStatus(t, service, machine.ID); !status.IsOnline || status.Request != nil {
		t.Errorf("approved machine = %+v; want it online", status)
	}
}

func TestARejectedMachineHearsItAndStaysOut(t *testing.T) {
	service, machine, _ := newClockedService(t)
	token := requestConnection(t, service, machine.ID)
	if err := service.RejectRequest(t.Context(), waitingMachine(t, service, machine.ID).Request.ID); err != nil {
		t.Fatalf("RejectRequest: %v", err)
	}
	wantState(t, service, token, ConnectionRejected)
	wantLockedOut(t, service, token)
	if status := machineStatus(t, service, machine.ID); status.Request != nil {
		t.Errorf("machine = %+v; want nothing left to answer", status)
	}
	if kinds, _ := machineEvents(t, service); !slices.Equal(kinds, []MachineEventKind{MachineRejected}) {
		t.Errorf("history = %v; want the rejection", kinds)
	}
}

func TestCommandsRequestsAndSessionsRunOut(t *testing.T) {
	service, machine, now := newClockedService(t)
	command, err := service.NewCommand(t.Context(), machine.ID)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	*now = now.Add(CommandLifetime)
	if _, _, err := service.RequestConnection(t.Context(), command, laptopHost); !errors.Is(err, ErrBadToken) {
		t.Errorf("an old command = %v; want ErrBadToken", err)
	}
	if status := machineStatus(t, service, machine.ID); status.Command != CommandExpired {
		t.Errorf("machine = %+v; want its command expired", status)
	}

	token := requestConnection(t, service, machine.ID)
	request := waitingMachine(t, service, machine.ID).Request
	for range 3 {
		*now = now.Add(requestLifetime - time.Second)
		wantState(t, service, token, ConnectionWaiting)
	}
	*now = now.Add(requestLifetime)
	if err := service.ApproveRequest(t.Context(), request.ID); !errors.Is(err, ErrRequestGone) {
		t.Errorf("approving a computer that gave up = %v; want ErrRequestGone", err)
	}
	wantLockedOut(t, service, token)

	_, token = connect(t, service, helper)
	*now = now.Add(sessionLifetime - time.Second)
	wantState(t, service, token, ConnectionApproved)
	*now = now.Add(time.Second)
	wantLockedOut(t, service, token)
}

func TestQuittingEndsTheSessionAndGivesItsVideosBack(t *testing.T) {
	service, _, _, leases := startHelped(t)
	machine, token := connect(t, service, helper)
	claimed := claim(t, service, 0)
	if err := service.EndSession(t.Context(), token); err != nil {
		t.Fatalf("EndSession: %v", err)
	}
	wantLockedOut(t, service, token)
	if held, _ := leases.snapshot(); held[deep].ClaimID == claimed.ID {
		t.Errorf("%s is still leased to the machine that quit", deep)
	}
	if status := machineStatus(t, service, machine.ID); status.IsOnline || len(status.Videos) != 0 {
		t.Errorf("machine after quitting = %+v; want it offline at once", status)
	}
	connect(t, service, helper)
	want := []MachineEventKind{MachineConnected, MachineDisconnected, MachineConnected}
	if kinds, _ := machineEvents(t, service); !slices.Equal(kinds, want) {
		t.Errorf("history = %v, want %v", kinds, want)
	}
}

func TestQuittingWhileWaitingWithdrawsTheRequest(t *testing.T) {
	service, machine, _ := newClockedService(t)
	token := requestConnection(t, service, machine.ID)
	if err := service.EndSession(t.Context(), token); err != nil {
		t.Fatalf("EndSession: %v", err)
	}
	if status := machineStatus(t, service, machine.ID); status.Request != nil {
		t.Errorf("machine = %+v; want no request left", status)
	}
}

func TestANewRunReplacesTheFormerOnlyOnceApproved(t *testing.T) {
	service, _, _, _ := startHelped(t)
	machine, former := connect(t, service, helper)
	claimed := claim(t, service, 0)
	next := requestConnection(t, service, machine.ID)
	if err := service.Heartbeat(t.Context(), claimed.ID, nil); err != nil {
		t.Errorf("Heartbeat while the next run waits = %v; want the former to keep its videos", err)
	}
	if _, err := service.Authenticate(t.Context(), former); err != nil {
		t.Errorf("Authenticate of the former run = %v", err)
	}
	if err := service.ApproveRequest(t.Context(), waitingMachine(t, service, machine.ID).Request.ID); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	wantLockedOut(t, service, former)
	wantState(t, service, next, ConnectionApproved)
	if err := service.Heartbeat(t.Context(), claimed.ID, nil); !errors.Is(err, ErrClaimGone) {
		t.Errorf("Heartbeat of the former run = %v; want ErrClaimGone", err)
	}
}

func TestARemovedMachineCannotBeLetIn(t *testing.T) {
	service, machine, _ := newClockedService(t)
	token := requestConnection(t, service, machine.ID)
	request := waitingMachine(t, service, machine.ID).Request
	if err := service.RemoveMachine(t.Context(), machine.ID); err != nil {
		t.Fatalf("RemoveMachine: %v", err)
	}
	if err := service.ApproveRequest(t.Context(), request.ID); !errors.Is(err, ErrRequestGone) {
		t.Errorf("ApproveRequest = %v; want ErrRequestGone", err)
	}
	wantLockedOut(t, service, token)
}
