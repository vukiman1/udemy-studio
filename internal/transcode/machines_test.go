package transcode

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMachines keeps machines in memory with the same rules as the SQLite store, except that new ones merge
// automatically; tests of staging turn that off.
type fakeMachines struct {
	mutex    sync.Mutex
	machines []Machine
	hashes   map[string]string
	shared   string
}

func newFakeMachines() *fakeMachines { return &fakeMachines{hashes: map[string]string{}} }

func (store *fakeMachines) find(matches func(Machine) bool) (Machine, bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	index := slices.IndexFunc(store.machines, matches)
	if index < 0 {
		return Machine{}, false, nil
	}
	return store.machines[index], true, nil
}

func (store *fakeMachines) Add(_ context.Context, id, name string) (bool, error) {
	if _, found, _ := store.find(func(machine Machine) bool { return strings.EqualFold(machine.Name, name) }); found {
		return false, nil
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.machines = append(store.machines, Machine{ID: id, Name: name, MergesAutomatically: true})
	return true, nil
}

func (store *fakeMachines) List(context.Context) ([]Machine, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return slices.SortedFunc(slices.Values(store.machines), func(a, b Machine) int { return cmp.Compare(a.Name, b.Name) }), nil
}

func (store *fakeMachines) Find(_ context.Context, id string) (Machine, bool, error) {
	return store.find(func(machine Machine) bool { return machine.ID == id })
}

func (store *fakeMachines) FindByName(_ context.Context, name string) (Machine, bool, error) {
	return store.find(func(machine Machine) bool { return strings.EqualFold(machine.Name, name) })
}

func (store *fakeMachines) FindByToken(_ context.Context, hash string) (Machine, bool, error) {
	return store.find(func(machine Machine) bool { return store.hashes[machine.ID] == hash })
}

func (store *fakeMachines) SetToken(_ context.Context, id, hash string) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for position := range store.machines {
		if store.machines[position].ID == id {
			store.machines[position].HasToken = true
			store.hashes[id] = hash
			return true, nil
		}
	}
	return false, nil
}

func (store *fakeMachines) SetMerging(_ context.Context, id string, isAutomatic bool) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for position := range store.machines {
		if store.machines[position].ID == id {
			store.machines[position].MergesAutomatically = isAutomatic
			return true, nil
		}
	}
	return false, nil
}

func (store *fakeMachines) See(_ context.Context, name string, at time.Time) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for position := range store.machines {
		if store.machines[position].Name == name {
			store.machines[position].LastSeen = at
		}
	}
	return nil
}

func (store *fakeMachines) Delete(_ context.Context, id string) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.machines = slices.DeleteFunc(store.machines, func(machine Machine) bool { return machine.ID == id })
	return nil
}

func (store *fakeMachines) SharedTokenHash(context.Context) (string, bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return store.shared, store.shared != "", nil
}

func (store *fakeMachines) DeleteSharedToken(context.Context) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.shared = ""
	return nil
}

func onlyMachine(t *testing.T, service *Service) MachineStatus {
	t.Helper()
	machines, _, err := service.Machines(t.Context())
	if err != nil || len(machines) != 1 {
		t.Fatalf("Machines = %+v, %v; want one", machines, err)
	}
	return machines[0]
}

// addMachine adds a machine and returns it with its token.
func addMachine(t *testing.T, service *Service, name string) (Machine, string) {
	t.Helper()
	machine, err := service.AddMachine(t.Context(), name)
	if err != nil {
		t.Fatalf("AddMachine(%q): %v", name, err)
	}
	token, err := service.NewMachineToken(t.Context(), machine.ID)
	if err != nil {
		t.Fatalf("NewMachineToken: %v", err)
	}
	return machine, token
}

func TestAMachineIsListedWithWhatItIsEncodingUntilItsResultIsIn(t *testing.T) {
	service, courseID, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	video := claimed.Videos[0]
	progress := []VideoProgress{{LectureID: video.LectureID, State: VideoEncoding, Encoded: 20 * time.Second}}
	if err := service.Heartbeat(t.Context(), claimed.ID, progress); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	status := onlyMachine(t, service)
	if status.Name != helper || status.HasToken || !status.IsOnline || status.Totals.Videos != 0 || len(status.Videos) != 1 {
		t.Fatalf("machine = %+v; want it online with one video", status)
	}
	if got := status.Videos[0]; got.CourseID != courseID || got.State != VideoEncoding || got.Encoded != 20*time.Second || got.Length != time.Minute {
		t.Errorf("video = %+v; want the progress it reported", got)
	}

	service.mutex.Lock()
	clear(service.claims)
	service.mutex.Unlock()
	if err := service.Heartbeat(t.Context(), claimed.ID, progress); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if rebuilt := onlyMachine(t, service); !slices.Equal(rebuilt.Videos, status.Videos) {
		t.Errorf("videos after the server forgot the claim, as in a restart = %+v; want %+v", rebuilt.Videos, status.Videos)
	}

	if outcome, err := upload(t, service, claimed, video, 400); err != nil || outcome.Kind != RemoteCompressed {
		t.Fatalf("AcceptResult = %+v, %v", outcome, err)
	}
	if status := onlyMachine(t, service); status.Totals != (WorkerTotals{Videos: 1, BytesBefore: 1000, BytesAfter: 400}) || len(status.Videos) != 0 {
		t.Errorf("machine after its result = %+v; want it counted", status)
	}
}

func TestASilentMachineIsOfflineAndAReleasedClaimEmpty(t *testing.T) {
	service, _, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	if err := service.ReleaseClaim(t.Context(), claimed.ID); err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	if status := onlyMachine(t, service); len(status.Videos) != 0 || !status.IsOnline {
		t.Errorf("machine after giving its claim back = %+v", status)
	}
	if err := service.deps.Machines.See(t.Context(), helper, time.Now().Add(-leaseDuration)); err != nil {
		t.Fatalf("See: %v", err)
	}
	if status := onlyMachine(t, service); status.IsOnline {
		t.Errorf("machine silent for a whole lease = %+v; want it offline", status)
	}
}

func TestEachMachineHasATokenOfItsOwn(t *testing.T) {
	service, _ := startService(t, newFakeVideos())
	first, firstToken := addMachine(t, service, " MacBook Pro ")
	second, secondToken := addMachine(t, service, "mac-mini")
	for token, want := range map[string]Machine{firstToken: first, secondToken: second} {
		if machine, err := service.Authenticate(t.Context(), token); err != nil || machine.ID != want.ID || machine.Name != want.Name {
			t.Errorf("Authenticate = %+v, %v; want %+v, whichever machine came last", machine, err, want)
		}
	}
	replaced, err := service.NewMachineToken(t.Context(), first.ID)
	if err != nil {
		t.Fatalf("NewMachineToken: %v", err)
	}
	for token, want := range map[string]error{firstToken: ErrBadToken, replaced: nil, secondToken: nil, "": ErrBadToken, "made up": ErrBadToken} {
		if _, err := service.Authenticate(t.Context(), token); !errors.Is(err, want) {
			t.Errorf("Authenticate(%q) after a new token for the first machine = %v; want %v", token, err, want)
		}
	}
	for name, want := range map[string]error{"MAC-MINI": ErrMachineExists, "  ": ErrBadMachineName, "Server": ErrBadMachineName, "two\nlines": ErrBadMachineName, strings.Repeat("é", 65): ErrBadMachineName} {
		if _, err := service.AddMachine(t.Context(), name); !errors.Is(err, want) {
			t.Errorf("AddMachine(%q) = %v; want %v", name, err, want)
		}
	}
	if _, err := service.NewMachineToken(t.Context(), "gone"); !errors.Is(err, ErrMachineNotFound) {
		t.Errorf("NewMachineToken of an unknown machine = %v", err)
	}
}

func TestARemovedMachineLosesItsVideosAndTheOthersKeepTheirs(t *testing.T) {
	service, _, _, leases := startHelped(t)
	removed, removedToken := addMachine(t, service, "old laptop")
	kept, keptToken := addMachine(t, service, "mac-mini")
	lost, ok, err := service.Claim(t.Context(), removed, "ignored", 1)
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, ok, err := service.Claim(t.Context(), kept, "ignored", 1); err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if err := service.RemoveMachine(t.Context(), removed.ID); err != nil {
		t.Fatalf("RemoveMachine: %v", err)
	}
	if _, err := service.Authenticate(t.Context(), removedToken); !errors.Is(err, ErrBadToken) {
		t.Errorf("Authenticate of a removed machine = %v; want ErrBadToken", err)
	}
	if err := service.Heartbeat(t.Context(), lost.ID, nil); !errors.Is(err, ErrClaimGone) {
		t.Errorf("Heartbeat of a removed machine's claim = %v; want ErrClaimGone", err)
	}
	if status := onlyMachine(t, service); status.Name != kept.Name || len(status.Videos) != 1 {
		t.Errorf("machines = %+v; want the other one still at work", status)
	}
	if _, err := service.Authenticate(t.Context(), keptToken); err != nil {
		t.Errorf("Authenticate of the machine kept = %v", err)
	}
	held, _ := leases.snapshot()
	for path, lease := range held {
		if lease.Worker == removed.Name {
			t.Errorf("%s is still leased to the removed machine", path)
		}
	}
	if err := service.RemoveMachine(t.Context(), removed.ID); !errors.Is(err, ErrMachineNotFound) {
		t.Errorf("RemoveMachine again = %v; want ErrMachineNotFound", err)
	}
}

func TestTheSharedTokenKeepsWorkingUntilTurnedOff(t *testing.T) {
	service, _, _, _ := startHelped(t)
	store, ok := service.deps.Machines.(*fakeMachines)
	if !ok {
		t.Fatal("the service has no fake machines")
	}
	store.shared = tokenHash("shared")
	machine, err := service.Authenticate(t.Context(), "shared")
	if err != nil || machine.ID != "" {
		t.Fatalf("Authenticate = %+v, %v; want no machine in particular", machine, err)
	}
	claimed, _, err := service.Claim(t.Context(), machine, "MacBook", 1)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	status := onlyMachine(t, service)
	if status.Name != "MacBook" || status.HasToken || len(status.Videos) != 1 {
		t.Fatalf("machine = %+v; want it listed by the name it gave", status)
	}
	token, err := service.NewMachineToken(t.Context(), status.ID)
	if err != nil {
		t.Fatalf("NewMachineToken: %v", err)
	}
	if err := service.Heartbeat(t.Context(), claimed.ID, nil); err != nil {
		t.Errorf("Heartbeat after its first own token = %v; want the running script to keep its videos", err)
	}
	if _, _, err := service.Claim(t.Context(), Machine{}, "server", 1); !errors.Is(err, ErrBadMachineName) {
		t.Errorf("Claim as the server = %v; want ErrBadMachineName", err)
	}
	if err := service.ForgetSharedToken(t.Context()); err != nil {
		t.Fatalf("ForgetSharedToken: %v", err)
	}
	if _, err := service.Authenticate(t.Context(), "shared"); !errors.Is(err, ErrBadToken) {
		t.Errorf("Authenticate with the shared token turned off = %v; want ErrBadToken", err)
	}
	if own, err := service.Authenticate(t.Context(), token); err != nil || own.ID != status.ID {
		t.Errorf("Authenticate with its own token = %+v, %v", own, err)
	}
}
