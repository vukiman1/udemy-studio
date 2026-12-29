package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

type learningTables struct {
	learning *LearningStore
	progress *ProgressStore
	notes    *NotesStore
}

func openLearningTables(t *testing.T) learningTables {
	t.Helper()
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return learningTables{learning: NewLearningStore(database), progress: NewProgressStore(database), notes: NewNotesStore(database)}
}

func (tables learningTables) snapshot(t *testing.T) learningbackup.Snapshot {
	t.Helper()
	snapshot, err := tables.learning.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	return snapshot
}

func TestApplyWritesProgressAndNotesTogether(t *testing.T) {
	tables := openLearningTables(t)
	createdAt := time.Date(2026, 12, 29, 7, 20, 0, 123456789, time.UTC)
	later := createdAt.Add(time.Hour)
	known, err := tables.notes.Create(t.Context(), notes.Note{LectureKey: "a", AtSeconds: 5, Body: "old", CreatedAt: createdAt, UpdatedAt: createdAt})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	record := progress.Record{LectureKey: "a", PositionSeconds: 60, DurationSeconds: 120, CompletedAt: &createdAt, UpdatedAt: later}
	added := notes.Note{LectureKey: "b", AtSeconds: 9, Body: "new", CreatedAt: createdAt, UpdatedAt: later}
	edited := known
	edited.Body, edited.UpdatedAt = "edited", later

	_, err = tables.learning.Apply(t.Context(), func(local learningbackup.Snapshot) learningbackup.Changes {
		if len(local.Notes) != 1 || local.Notes[0].ID != known.ID {
			t.Errorf("plan sees notes %+v, want the one on this machine", local.Notes)
		}
		return learningbackup.Changes{Progress: []progress.Record{record}, NewNotes: []notes.Note{added}, EditedNotes: []notes.Note{edited}}
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	added.ID = known.ID + 1
	want := learningbackup.Snapshot{Progress: []progress.Record{record}, Notes: []notes.Note{edited, added}}
	if diff := cmp.Diff(want, tables.snapshot(t)); diff != "" {
		t.Errorf("tables after Apply (-want +got):\n%s", diff)
	}
}

func TestAFailedApplyLeavesNothingBehind(t *testing.T) {
	tables := openLearningTables(t)
	now := time.Now().UTC()
	_, err := tables.learning.Apply(t.Context(), func(learningbackup.Snapshot) learningbackup.Changes {
		return learningbackup.Changes{
			Progress:    []progress.Record{{LectureKey: "a", PositionSeconds: 1, DurationSeconds: 10, UpdatedAt: now}},
			NewNotes:    []notes.Note{{LectureKey: "a", Body: "SYN", CreatedAt: now, UpdatedAt: now}},
			EditedNotes: []notes.Note{{ID: 404, Body: "gone", UpdatedAt: now}},
		}
	})
	if !errors.Is(err, notes.ErrNotFound) {
		t.Errorf("Apply = %v, want ErrNotFound for the missing note", err)
	}
	if snapshot := tables.snapshot(t); !snapshot.IsEmpty() {
		t.Errorf("a failed Apply left %+v", snapshot)
	}
}

func TestProgressSavedDuringApplyIsKept(t *testing.T) {
	tables := openLearningTables(t)
	now := time.Now().UTC()
	saved := make(chan error, 1)
	_, err := tables.learning.Apply(t.Context(), func(learningbackup.Snapshot) learningbackup.Changes {
		go func() {
			saved <- tables.progress.Upsert(context.WithoutCancel(t.Context()), progress.Record{LectureKey: "a", PositionSeconds: 90, DurationSeconds: 120, UpdatedAt: now.Add(time.Minute)})
		}()
		return learningbackup.Changes{Progress: []progress.Record{{LectureKey: "a", PositionSeconds: 10, DurationSeconds: 120, CompletedAt: &now, UpdatedAt: now}}}
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := <-saved; err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	records := tables.snapshot(t).Progress
	if len(records) != 1 || records[0].PositionSeconds != 90 || !records[0].IsCompleted() {
		t.Errorf("progress = %+v, want the position saved meanwhile and the restored completion", records)
	}
}

func TestTheInstallationIsRememberedPerAccount(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewInstallationStore(database)
	if _, found, err := store.Load(t.Context(), "a@example.com"); found || err != nil {
		t.Fatalf("Load before Save = %t, %v; want nothing", found, err)
	}
	lastBackupAt := time.Date(2026, 12, 29, 7, 20, 0, 0, time.UTC)
	want := learningbackup.Installation{ID: "id", LastMD5: "last", LastBackupAt: &lastBackupAt, PendingMD5: "pending", ReplacedID: "replaced"}
	if err := store.Save(t.Context(), "a@example.com", want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, _, err := store.Load(t.Context(), "a@example.com")
	if diff := cmp.Diff(want, got); diff != "" || err != nil {
		t.Errorf("Load = %v, mismatch (-want +got):\n%s", err, diff)
	}
	if _, found, err := store.Load(t.Context(), "b@example.com"); found || err != nil {
		t.Errorf("another account = %t, %v; want nothing", found, err)
	}
}
