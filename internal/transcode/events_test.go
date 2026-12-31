package transcode

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeEvents struct {
	mutex  sync.Mutex
	events []MachineEvent
}

func (store *fakeEvents) Record(_ context.Context, event MachineEvent) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.events = append(store.events, event)
	return nil
}

func (store *fakeEvents) List(_ context.Context, worker string, limit int) ([]MachineEvent, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	var listed []MachineEvent
	for _, event := range slices.Backward(store.events) {
		if event.Worker == worker && len(listed) < limit {
			listed = append(listed, event)
		}
	}
	return listed, nil
}

func machineEvents(t *testing.T, service *Service) ([]MachineEventKind, []ListedEvent) {
	t.Helper()
	listed, err := service.MachineEvents(t.Context(), helper)
	if err != nil {
		t.Fatalf("MachineEvents: %v", err)
	}
	kinds := make([]MachineEventKind, len(listed))
	for position, event := range listed {
		kinds[position] = event.Kind
	}
	return kinds, listed
}

func TestTheHistoryTellsWhatAMachineDid(t *testing.T) {
	service, _, _, _, waiting := startStaged(t)
	service.Merge(t.Context(), []string{waiting.ID, "unknown"})
	kinds, listed := machineEvents(t, service)
	if want := []MachineEventKind{MachineMerged, MachineCompressed, MachineConnected}; !slices.Equal(kinds, want) {
		t.Fatalf("history = %v, want %v", kinds, want)
	}
	for _, event := range listed[:2] {
		if event.LectureTitle != waiting.LectureTitle || event.Videos != 1 || event.BytesBefore != 1000 || event.BytesAfter != 400 {
			t.Errorf("event = %+v; want the video with its sizes", event)
		}
	}
}

func TestASilenceIsInTheHistoryOnceTheMachineIsBack(t *testing.T) {
	service, _, _, _ := startHelped(t)
	claimed := claim(t, service, 1)
	if err := service.Heartbeat(t.Context(), claimed.ID, nil, nil); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if kinds, _ := machineEvents(t, service); !slices.Equal(kinds, []MachineEventKind{MachineConnected}) {
		t.Fatalf("history while it keeps working = %v, want one connection", kinds)
	}
	lastSeen := time.Now().Add(-time.Hour)
	if err := service.deps.Machines.See(t.Context(), helper, lastSeen); err != nil {
		t.Fatalf("See: %v", err)
	}
	if err := service.ReportFailure(t.Context(), claimed.ID, claimed.Videos[0].LectureID, "ffmpeg crashed"); err != nil {
		t.Fatalf("ReportFailure: %v", err)
	}
	if _, _, err := service.Claim(t.Context(), connected(t, service, helper), 1); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	kinds, listed := machineEvents(t, service)
	if want := []MachineEventKind{MachineConnected, MachineDisconnected, MachineFailed, MachineConnected}; !slices.Equal(kinds, want) {
		t.Fatalf("history = %v, want %v", kinds, want)
	}
	if !listed[1].At.Equal(lastSeen) || listed[2].Reason != "ffmpeg crashed" {
		t.Errorf("silence at %v, failure %q", listed[1].At, listed[2].Reason)
	}
}

func TestSeveralDiscardedAtOnceAreOneEvent(t *testing.T) {
	tally := stagedTally{}
	tally.add(Staged{Worker: helper, Path: "a.mp4", SourceSize: 10, BytesAfter: 4})
	tally.add(Staged{Worker: helper, Path: "b.mp4", SourceSize: 20, BytesAfter: 6})
	if got := tally[helper]; got.Videos != 2 || got.Path != "" || got.BytesBefore != 30 || got.BytesAfter != 10 {
		t.Errorf("tally = %+v", got)
	}
}
