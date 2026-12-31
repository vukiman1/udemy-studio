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
	isClosed bool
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

func (store *fakeMachines) StartSession(_ context.Context, id, hash string, host MachineHost, at time.Time) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for position := range store.machines {
		if store.machines[position].ID == id {
			store.machines[position].HasSession = true
			store.machines[position].LastSeen = at
			store.machines[position].Host = host
			store.hashes[id] = hash
			return true, nil
		}
	}
	return false, nil
}

func (store *fakeMachines) EndSession(_ context.Context, hash string) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for position, machine := range store.machines {
		if store.hashes[machine.ID] == hash {
			store.machines[position].HasSession = false
			delete(store.hashes, machine.ID)
		}
	}
	return nil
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

func (store *fakeMachines) AcceptsRequests(context.Context) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return !store.isClosed, nil
}

func (store *fakeMachines) SetAcceptsRequests(_ context.Context, accepts bool) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.isClosed = !accepts
	return nil
}

func (store *fakeMachines) Delete(_ context.Context, id string) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.machines = slices.DeleteFunc(store.machines, func(machine Machine) bool { return machine.ID == id })
	return nil
}

func onlyMachine(t *testing.T, service *Service) MachineStatus {
	t.Helper()
	machines, err := service.Machines(t.Context())
	if err != nil || len(machines) != 1 {
		t.Fatalf("Machines = %+v, %v; want one", machines, err)
	}
	return machines[0]
}

func TestAMachineIsListedWithWhatItIsEncodingUntilItsResultIsIn(t *testing.T) {
	service, courseID, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	video := claimed.Videos[0]
	progress := []VideoProgress{{LectureID: video.LectureID, State: VideoEncoding, Encoded: 20 * time.Second}}
	load := &MachineLoad{CPUPercent: 85, Thermal: ThermalWarm}
	if err := service.Heartbeat(t.Context(), claimed.ID, progress, load); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	status := onlyMachine(t, service)
	if status.Load == nil || *status.Load != *load {
		t.Errorf("load = %+v; want what the machine reported", status.Load)
	}
	if status.Name != helper || !status.IsOnline || status.Totals.Videos != 0 || len(status.Videos) != 1 {
		t.Fatalf("machine = %+v; want it online with one video", status)
	}
	if got := status.Videos[0]; got.CourseID != courseID || got.State != VideoEncoding || got.Encoded != 20*time.Second || got.Length != time.Minute {
		t.Errorf("video = %+v; want the progress it reported", got)
	}

	service.mutex.Lock()
	clear(service.claims)
	service.mutex.Unlock()
	if err := service.Heartbeat(t.Context(), claimed.ID, progress, nil); err != nil {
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

func TestEachMachineHasASessionOfItsOwn(t *testing.T) {
	service, _ := startService(t, newFakeVideos())
	first, firstToken := connect(t, service, " MacBook Pro ")
	second, secondToken := connect(t, service, "mac-mini")
	for token, want := range map[string]Machine{firstToken: first, secondToken: second} {
		if machine, err := service.Authenticate(t.Context(), token); err != nil || machine.ID != want.ID || machine.Name != want.Name {
			t.Errorf("Authenticate = %+v, %v; want %+v, whichever machine came last", machine, err, want)
		}
	}
	for _, token := range []string{"", "made up"} {
		wantLockedOut(t, service, token)
	}
	requestConnection(t, service)
	for _, name := range []string{"  ", "Server", "two\nlines", strings.Repeat("é", 65)} {
		if err := service.ApproveRequest(t.Context(), onlyRequest(t, service).ID, name); !errors.Is(err, ErrBadMachineName) {
			t.Errorf("ApproveRequest as %q = %v; want ErrBadMachineName", name, err)
		}
	}
}

func TestARemovedMachineLosesItsVideosAndTheOthersKeepTheirs(t *testing.T) {
	service, _, _, leases := startHelped(t)
	removed, removedToken := connect(t, service, "old laptop")
	kept, keptToken := connect(t, service, "mac-mini")
	lost, ok, err := service.Claim(t.Context(), removed, 1)
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, ok, err := service.Claim(t.Context(), kept, 1); err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if err := service.RemoveMachine(t.Context(), removed.ID); err != nil {
		t.Fatalf("RemoveMachine: %v", err)
	}
	if _, err := service.Authenticate(t.Context(), removedToken); !errors.Is(err, ErrBadToken) {
		t.Errorf("Authenticate of a removed machine = %v; want ErrBadToken", err)
	}
	if err := service.Heartbeat(t.Context(), lost.ID, nil, nil); !errors.Is(err, ErrClaimGone) {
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
