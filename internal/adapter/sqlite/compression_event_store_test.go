package sqlite

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/transcode"
)

func TestTheEventsOfAMachineAreListedNewestFirst(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionEventStore(database)
	start := time.UnixMilli(1_800_000_000_000)
	failed := transcode.MachineEvent{Worker: "mac", At: start.Add(time.Minute), Kind: transcode.MachineFailed, Path: "a.mp4", Videos: 1, BytesBefore: 10, BytesAfter: 5, Reason: "boom"}
	for _, event := range []transcode.MachineEvent{
		{Worker: "mac", At: start, Kind: transcode.MachineConnected},
		failed,
		{Worker: "pc", At: start, Kind: transcode.MachineConnected},
	} {
		if err := store.Record(t.Context(), event); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	events, err := store.List(t.Context(), "mac", 10)
	if err != nil || len(events) != 2 || events[0] != failed || events[1].Kind != transcode.MachineConnected {
		t.Errorf("List = %+v, %v", events, err)
	}
	if events, err := store.List(t.Context(), "mac", 1); err != nil || len(events) != 1 {
		t.Errorf("List of one = %+v, %v", events, err)
	}
}
