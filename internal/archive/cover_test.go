package archive_test

import (
	"errors"
	"testing"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

func (bench *downloadBench) wantCover(t *testing.T, want string) {
	t.Helper()
	if cover, err := bench.service.Cover(t.Context(), bench.courseID); err != nil || string(cover) != want {
		t.Errorf("Cover = %q, %v; want %q", cover, err, want)
	}
}

func TestACourseKeepsItsCoverOnceItsChaptersAreOnlyOnDrive(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	if _, err := bench.removeChapters(t, intro, deep); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if summary := bench.archived(t)["go"]; summary.IsHere || !summary.HasCover {
		t.Errorf("summary = %+v, want it only on Drive, with a cover", summary)
	}
	bench.vault.Fail(googleaccount.ErrUnreachable)
	bench.wantCover(t, "cover")
}

func TestAMachineWithoutTheCourseFetchesItsCoverOnce(t *testing.T) {
	t.Parallel()
	sender := newArchivedBench(t)
	machine := newMachine(t, sender)
	machine.courseID = sender.courseID
	if err := machine.service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	machine.wantCover(t, "cover")
	machine.vault.Fail(googleaccount.ErrUnreachable)
	machine.wantCover(t, "cover")
}

func TestACourseWithoutACoverOnDriveSaysSo(t *testing.T) {
	t.Parallel()
	sender := newArchivedBench(t)
	machine := newMachine(t, sender)
	machine.courseID = sender.courseID
	if err := machine.service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	machine.vault.Lose("cover.jpg")
	for _, courseID := range []string{sender.courseID, "unknown"} {
		if _, err := machine.service.Cover(t.Context(), courseID); !errors.Is(err, archive.ErrNoCover) {
			t.Errorf("Cover(%s) = %v, want %v", courseID, err, archive.ErrNoCover)
		}
	}
}
