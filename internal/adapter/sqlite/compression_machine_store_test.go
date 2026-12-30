package sqlite

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

func TestMachinesAreFoundByNameAndTokenUntilDeleted(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionMachineStore(database)
	for _, machine := range []struct {
		id, name string
		want     bool
	}{{"1", "MacBook", true}, {"2", "mac-mini", true}, {"3", "macbook", false}} {
		if added, err := store.Add(t.Context(), machine.id, machine.name); err != nil || added != machine.want {
			t.Errorf("Add(%q) = %v, %v; want %v", machine.name, added, err, machine.want)
		}
	}
	if machine, found, err := store.FindByName(t.Context(), "MACBOOK"); err != nil || !found || machine.ID != "1" || machine.HasToken || !machine.LastSeen.IsZero() {
		t.Errorf("FindByName = %+v, %v, %v; want the first, never seen and without a token", machine, found, err)
	}
	if set, err := store.SetToken(t.Context(), "1", "hash"); err != nil || !set {
		t.Fatalf("SetToken = %v, %v", set, err)
	}
	if set, err := store.SetToken(t.Context(), "gone", "other"); err != nil || set {
		t.Errorf("SetToken of an unknown machine = %v, %v; want false", set, err)
	}
	if machine, _, _ := store.Find(t.Context(), "1"); machine.MergesAutomatically {
		t.Error("a new machine merges automatically; want its encodes to wait")
	}
	if set, err := store.SetMerging(t.Context(), "1", true); err != nil || !set {
		t.Errorf("SetMerging = %v, %v", set, err)
	}
	if machine, _, _ := store.Find(t.Context(), "1"); !machine.MergesAutomatically {
		t.Error("SetMerging was not kept")
	}
	seen := time.UnixMilli(1_800_000_000_000)
	if err := store.See(t.Context(), "MacBook", seen); err != nil {
		t.Fatalf("See: %v", err)
	}
	if machine, found, err := store.FindByToken(t.Context(), "hash"); err != nil || !found || machine.ID != "1" || !machine.HasToken || !machine.LastSeen.Equal(seen) {
		t.Errorf("FindByToken = %+v, %v, %v", machine, found, err)
	}
	if err := store.Delete(t.Context(), "1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, found, err := store.FindByToken(t.Context(), "hash"); err != nil || found {
		t.Errorf("FindByToken after Delete = %v, %v; want none", found, err)
	}
	if machines, err := store.List(t.Context()); err != nil || len(machines) != 1 || machines[0].Name != "mac-mini" {
		t.Errorf("List = %+v, %v; want the one left", machines, err)
	}
}

func TestTheSharedTokenOfOlderVersionsWorksUntilDeleted(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionMachineStore(database)
	if err := gen.New(database).PutSetting(t.Context(), gen.PutSettingParams{Key: "compression_worker_token_sha256", Value: "old"}); err != nil {
		t.Fatalf("PutSetting: %v", err)
	}
	if hash, found, err := store.SharedTokenHash(t.Context()); err != nil || !found || hash != "old" {
		t.Errorf("SharedTokenHash = %q, %v, %v", hash, found, err)
	}
	if err := store.DeleteSharedToken(t.Context()); err != nil {
		t.Fatalf("DeleteSharedToken: %v", err)
	}
	if _, found, err := store.SharedTokenHash(t.Context()); err != nil || found {
		t.Errorf("SharedTokenHash after deleting it = %v, %v", found, err)
	}
}

func TestWhatEachMachineCompressedAddsUp(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionHistoryStore(database)
	for path, worker := range map[string]string{"a.mp4": "mac", "b.mp4": "mac", "c.mp4": "server"} {
		if err := store.Record(t.Context(), transcode.HistoryEntry{Path: path, Worker: worker, FinishedAt: time.Now(), BytesBefore: 1000, BytesAfter: 100}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	totals, err := store.TotalsByWorker(t.Context())
	if err != nil || len(totals) != 2 || totals["mac"] != (transcode.WorkerTotals{Videos: 2, BytesBefore: 2000, BytesAfter: 200}) {
		t.Errorf("TotalsByWorker = %+v, %v", totals, err)
	}
}
