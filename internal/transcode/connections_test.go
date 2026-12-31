package transcode

import (
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
)

const laptopAddress = "192.0.2.1"

var laptopHost = MachineHost{Name: "Ans-Laptop", OS: "macOS 27.3", CPU: "Apple M1 Pro", Cores: 10, MemoryBytes: 16 << 30}

func connect(t *testing.T, service *Service, name string) (Machine, string) {
	t.Helper()
	token := requestConnection(t, service)
	if err := service.ApproveRequest(t.Context(), onlyRequest(t, service).ID, name); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	machine, err := service.Authenticate(t.Context(), token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	return machine, token
}

func requestConnection(t *testing.T, service *Service) string {
	t.Helper()
	token, err := service.RequestConnection(t.Context(), laptopHost, HostUse{}, laptopAddress)
	if err != nil {
		t.Fatalf("RequestConnection: %v", err)
	}
	return token
}

func waitingRequests(t *testing.T, service *Service) []ConnectionRequest {
	t.Helper()
	requests, err := service.Requests(t.Context())
	if err != nil {
		t.Fatalf("Requests: %v", err)
	}
	return requests
}

func onlyRequest(t *testing.T, service *Service) ConnectionRequest {
	t.Helper()
	requests := waitingRequests(t, service)
	if len(requests) != 1 {
		t.Fatalf("requests = %+v; want one", requests)
	}
	return requests[0]
}

func newClockedService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	now := time.Now()
	leases := newFakeLeases()
	catalog, err := library.NewCatalog(fstest.MapFS{})
	if err != nil {
		t.Fatalf("NewCatalog: %v", err)
	}
	return NewService(Deps{
		Catalog: catalog, Machines: newFakeMachines(), Leases: leases, History: leases, Events: &fakeEvents{},
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now },
	}), &now
}

func wantState(t *testing.T, service *Service, token string, want ConnectionState) {
	t.Helper()
	if state, _, err := service.ConnectionState(t.Context(), token); err != nil || state != want {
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
	service, _ := newClockedService(t)
	token := requestConnection(t, service)
	wantState(t, service, token, ConnectionWaiting)
	wantLockedOut(t, service, token)
	request := onlyRequest(t, service)
	if request.Host != laptopHost || request.KnownAs != "" {
		t.Errorf("request = %+v; want the computer that asks, not known yet", request)
	}

	if err := service.ApproveRequest(t.Context(), request.ID, " Office PC "); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	if state, name, err := service.ConnectionState(t.Context(), token); err != nil || state != ConnectionApproved || name != "Office PC" {
		t.Errorf("ConnectionState = %q, %q, %v; want it approved as Office PC", state, name, err)
	}
	if err := service.ApproveRequest(t.Context(), request.ID, "Office PC"); !errors.Is(err, ErrRequestGone) {
		t.Errorf("approving it again = %v; want ErrRequestGone", err)
	}
	if status := onlyMachine(t, service); !status.IsOnline || status.Host != laptopHost {
		t.Errorf("approved machine = %+v; want it online with what it runs on", status)
	}
	if requests := waitingRequests(t, service); len(requests) != 0 {
		t.Errorf("requests = %+v; want none left", requests)
	}
}

func TestAComputerUsedBeforeIsOfferedItsNameAndKeepsItsPlace(t *testing.T) {
	service, now := newClockedService(t)
	connect(t, service, "Old name")
	*now = now.Add(time.Minute)
	first, former := connect(t, service, "Office PC")
	token := requestConnection(t, service)
	request := onlyRequest(t, service)
	if request.KnownAs != "Office PC" {
		t.Errorf("known as %q; want the name it last ran under", request.KnownAs)
	}
	lookalike := laptopHost
	lookalike.CPU = "Intel(R) Core(TM) i7-12700H"
	if _, err := service.RequestConnection(t.Context(), lookalike, HostUse{}, laptopAddress); err != nil {
		t.Fatalf("RequestConnection: %v", err)
	}
	for _, waiting := range waitingRequests(t, service) {
		if waiting.Host == lookalike && waiting.KnownAs != "" {
			t.Errorf("another computer of the same name is known as %q; want it unknown", waiting.KnownAs)
		}
	}
	if err := service.ApproveRequest(t.Context(), request.ID, "OFFICE pc"); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	if again, err := service.Authenticate(t.Context(), token); err != nil || again.ID != first.ID || again.Name != first.Name {
		t.Errorf("machine = %+v, %v; want %+v used again", again, err, first)
	}
	wantLockedOut(t, service, former)
}

func TestARejectedMachineHearsItAndStaysOut(t *testing.T) {
	service, now := newClockedService(t)
	connect(t, service, helper)
	*now = now.Add(time.Second)
	token := requestConnection(t, service)
	if err := service.RejectRequest(t.Context(), onlyRequest(t, service).ID); err != nil {
		t.Fatalf("RejectRequest: %v", err)
	}
	wantState(t, service, token, ConnectionRejected)
	wantLockedOut(t, service, token)
	if requests := waitingRequests(t, service); len(requests) != 0 {
		t.Errorf("requests = %+v; want nothing left to answer", requests)
	}
	if kinds, _ := machineEvents(t, service); !slices.Equal(kinds, []MachineEventKind{MachineRejected, MachineConnected}) {
		t.Errorf("history = %v; want the rejection", kinds)
	}
}

func TestRequestsAndSessionsRunOut(t *testing.T) {
	service, now := newClockedService(t)
	silent := requestConnection(t, service)
	request := onlyRequest(t, service)
	*now = now.Add(requestSilence)
	if err := service.ApproveRequest(t.Context(), request.ID, helper); !errors.Is(err, ErrRequestGone) {
		t.Errorf("approving a computer that gave up = %v; want ErrRequestGone", err)
	}
	wantLockedOut(t, service, silent)

	patient := requestConnection(t, service)
	asked := *now
	for now.Sub(asked) < requestLifetime-requestSilence {
		*now = now.Add(requestSilence - time.Second)
		wantState(t, service, patient, ConnectionWaiting)
	}
	*now = asked.Add(requestLifetime)
	if _, _, err := service.ConnectionState(t.Context(), patient); !errors.Is(err, ErrBadToken) {
		t.Errorf("a request nobody answered = %v; want ErrBadToken", err)
	}

	_, token := connect(t, service, helper)
	*now = now.Add(sessionLifetime - time.Second)
	wantState(t, service, token, ConnectionApproved)
	*now = now.Add(time.Second)
	wantLockedOut(t, service, token)
}

func TestOnlyAFewMachinesMayWaitAndOneAddressMayNotKeepAsking(t *testing.T) {
	service, now := newClockedService(t)
	ask := func(address string) error {
		_, err := service.RequestConnection(t.Context(), laptopHost, HostUse{}, address)
		return err
	}
	for range maxWaitingRequests {
		if err := ask(laptopAddress); err != nil {
			t.Fatalf("RequestConnection: %v", err)
		}
	}
	if err := ask("192.0.2.2"); !errors.Is(err, ErrTooManyRequests) {
		t.Errorf("one more waiting = %v; want ErrTooManyRequests", err)
	}
	for range maxRequestsPerAddress - maxWaitingRequests {
		*now = now.Add(requestSilence)
		if err := ask(laptopAddress); err != nil {
			t.Fatalf("RequestConnection: %v", err)
		}
	}
	*now = now.Add(requestSilence)
	if err := ask(laptopAddress); !errors.Is(err, ErrTooManyRequests) {
		t.Errorf("an address that keeps asking = %v; want ErrTooManyRequests", err)
	}
	if err := ask("192.0.2.2"); err != nil {
		t.Errorf("another address = %v; want it to wait", err)
	}
	*now = now.Add(requestLifetime)
	if err := ask(laptopAddress); err != nil {
		t.Errorf("the same address later = %v; want it to wait", err)
	}
}

func TestManyAddressesTogetherAreLimitedToo(t *testing.T) {
	service, _ := newClockedService(t)
	for asked := range maxRecentRequests + 1 {
		token, err := service.RequestConnection(t.Context(), laptopHost, HostUse{}, strconv.Itoa(asked))
		if isOver := asked == maxRecentRequests; isOver != errors.Is(err, ErrTooManyRequests) {
			t.Fatalf("request %d = %v", asked+1, err)
		}
		if err := service.EndSession(t.Context(), token); err != nil {
			t.Fatalf("EndSession: %v", err)
		}
	}
}

func TestTurningRequestsOffDropsThoseWaitingAndKeepsSessions(t *testing.T) {
	service, _ := newClockedService(t)
	_, session := connect(t, service, helper)
	waiting := requestConnection(t, service)
	if err := service.SetAcceptsRequests(t.Context(), false); err != nil {
		t.Fatalf("SetAcceptsRequests: %v", err)
	}
	if _, err := service.RequestConnection(t.Context(), laptopHost, HostUse{}, laptopAddress); !errors.Is(err, ErrRequestsOff) {
		t.Errorf("RequestConnection = %v; want ErrRequestsOff", err)
	}
	wantLockedOut(t, service, waiting)
	wantState(t, service, session, ConnectionApproved)
}

func TestQuittingEndsTheSessionAndGivesItsVideosBack(t *testing.T) {
	service, _, _, leases := startHelped(t)
	_, token := connect(t, service, helper)
	claimed := claim(t, service, 0)
	if err := service.EndSession(t.Context(), token); err != nil {
		t.Fatalf("EndSession: %v", err)
	}
	wantLockedOut(t, service, token)
	if held, _ := leases.snapshot(); held[deep].ClaimID == claimed.ID {
		t.Errorf("%s is still leased to the machine that quit", deep)
	}
	if status := onlyMachine(t, service); status.IsOnline || len(status.Videos) != 0 {
		t.Errorf("machine after quitting = %+v; want it offline at once", status)
	}
	connect(t, service, helper)
	want := []MachineEventKind{MachineConnected, MachineDisconnected, MachineConnected}
	if kinds, _ := machineEvents(t, service); !slices.Equal(kinds, want) {
		t.Errorf("history = %v, want %v", kinds, want)
	}
}

func TestQuittingWhileWaitingWithdrawsTheRequest(t *testing.T) {
	service, _ := newClockedService(t)
	token := requestConnection(t, service)
	if err := service.EndSession(t.Context(), token); err != nil {
		t.Fatalf("EndSession: %v", err)
	}
	if requests := waitingRequests(t, service); len(requests) != 0 {
		t.Errorf("requests = %+v; want none left", requests)
	}
}

func TestANewRunReplacesTheFormerOnlyOnceApproved(t *testing.T) {
	service, _, _, _ := startHelped(t)
	_, former := connect(t, service, helper)
	claimed := claim(t, service, 0)
	next := requestConnection(t, service)
	if err := service.Heartbeat(t.Context(), claimed.ID, nil, nil); err != nil {
		t.Errorf("Heartbeat while the next run waits = %v; want the former to keep its videos", err)
	}
	if _, err := service.Authenticate(t.Context(), former); err != nil {
		t.Errorf("Authenticate of the former run = %v", err)
	}
	if err := service.ApproveRequest(t.Context(), onlyRequest(t, service).ID, helper); err != nil {
		t.Fatalf("ApproveRequest: %v", err)
	}
	wantLockedOut(t, service, former)
	wantState(t, service, next, ConnectionApproved)
	if err := service.Heartbeat(t.Context(), claimed.ID, nil, nil); !errors.Is(err, ErrClaimGone) {
		t.Errorf("Heartbeat of the former run = %v; want ErrClaimGone", err)
	}
}
