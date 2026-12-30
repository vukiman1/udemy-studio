package sqlite

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/transcode"
)

func TestAStagedEncodeIsKeptUntilDeleted(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionStagedStore(database)
	want := transcode.Staged{
		ID: "1", Path: leasedVideo, StagedPath: ".compressed/m/1.mp4", Worker: "mac", At: time.UnixMilli(1_800_000_000_123),
		SourceSize: 1000, SourceModTime: time.Unix(1_700_000_000, 456), BytesAfter: 100, SSIMMin: 0.97,
	}
	if err := store.Save(t.Context(), want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	second := want
	second.ID = "2"
	if err := store.Save(t.Context(), second); err == nil {
		t.Error("a second encode of the same video was saved; want one per video")
	}
	if staged, found, err := store.Find(t.Context(), "1"); err != nil || !found || staged != want {
		t.Errorf("Find = %+v, %v, %v; want %+v", staged, found, err, want)
	}
	if staged, found, err := store.FindOf(t.Context(), leasedVideo); err != nil || !found || staged != want {
		t.Errorf("FindOf = %+v, %v, %v; want %+v", staged, found, err, want)
	}
	if all, err := store.List(t.Context()); err != nil || len(all) != 1 || all[0] != want {
		t.Errorf("List = %+v, %v", all, err)
	}
	if err := store.Delete(t.Context(), "1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, found, err := store.Find(t.Context(), "1"); err != nil || found {
		t.Errorf("Find after Delete = %v, %v; want none", found, err)
	}
}
