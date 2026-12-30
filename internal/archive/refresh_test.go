package archive_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

func (bench *bench) archived(t *testing.T) map[string]archive.Summary {
	t.Helper()
	summaries, err := bench.service.Archived(t.Context())
	if err != nil {
		t.Fatalf("Archived: %v", err)
	}
	byTitle := map[string]archive.Summary{}
	for _, summary := range summaries {
		byTitle[summary.Title] = summary
	}
	return byTitle
}

func newMachine(t *testing.T, sender *downloadBench) *downloadBench {
	t.Helper()
	machine := newDownloadBench(t)
	machine.vault, machine.original = sender.vault, sender.original
	machine.remove(t, "go")
	machine.remove(t, "rust")
	machine.serve(t, machine.local.FS(), machine.local)
	return machine
}

func TestCoursesOnDriveAreFoundOnANewMachine(t *testing.T) {
	t.Parallel()
	sender := newArchivedBench(t)
	rust := sender.send(t, "rust", intro).CourseID
	machine := newMachine(t, sender)
	machine.work(t)
	for deadline := time.Now().Add(waitLimit); len(machine.archived(t)) < 2 && time.Now().Before(deadline); time.Sleep(waitStep) {
	}
	want := map[string]archive.Summary{
		"go":   {CourseID: sender.courseID, Title: "go", ArchivedChapters: 2, TotalChapters: 2, AwayChapters: 2, SizeBytes: 27, HasCover: true},
		"rust": {CourseID: rust, Title: "rust", ArchivedChapters: 1, TotalChapters: 1, AwayChapters: 1, SizeBytes: 7},
	}
	if diff := cmp.Diff(want, machine.archived(t)); diff != "" {
		t.Fatalf("courses on Drive (-want +got):\n%s", diff)
	}
	if run := machine.download(t, intro); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done", run)
	}
	partly := want["go"]
	partly.IsHere, partly.AwayChapters = true, 1
	if diff := cmp.Diff(partly, machine.archived(t)["go"]); diff != "" {
		t.Errorf("after one chapter came back (-want +got):\n%s", diff)
	}
}

func TestRefreshForgetsOnlyWhatIsReallyGone(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	rust := bench.send(t, "rust", intro).CourseID
	refresh := func(want error, wantTitles ...string) {
		t.Helper()
		if err := bench.service.Refresh(t.Context()); !errors.Is(err, want) {
			t.Fatalf("Refresh = %v, want %v", err, want)
		}
		listed := bench.archived(t)
		for _, title := range wantTitles {
			if _, isListed := listed[title]; !isListed {
				t.Errorf("%s is not listed: %+v", title, listed)
			}
		}
		if len(listed) != len(wantTitles) {
			t.Errorf("listed %+v, want %v", listed, wantTitles)
		}
	}
	bench.vault.Fail(googleaccount.ErrUnreachable)
	refresh(googleaccount.ErrUnreachable, "go", "rust")
	bench.vault.Fail(nil)

	readable := bench.vault.Catalog(rust)
	bench.vault.SetCatalog(rust, "{")
	bench.vault.Lose(deep + "/003 - C.mp4")
	refresh(nil, "go", "rust")
	if chapters := bench.archived(t)["go"].ArchivedChapters; chapters != 1 {
		t.Errorf("go has %d chapters on Drive, want the broken one left out", chapters)
	}

	bench.vault.SetCatalog(rust, readable)
	bench.vault.SetCatalog(bench.courseID, "")
	refresh(nil, "rust")
}

func TestRefreshNeverMixesAccounts(t *testing.T) {
	t.Parallel()
	bench := newDownloadBench(t)
	file := bench.vault.Add(bench.courseID, videoA, "video a")
	bench.editCatalog(t, bench.courseID, func(catalog archive.Catalog) archive.Catalog {
		catalog.Course = archive.CatalogCourse{ID: bench.courseID, Dir: "go", Title: "go"}
		catalog.Files = []archive.CatalogFile{file}
		return catalog
	})
	bench.vault.OnOpen(func() { bench.account.Switch("other@example.com") })
	if err := bench.service.Refresh(t.Context()); !errors.Is(err, archive.ErrAccountChanged) {
		t.Errorf("Refresh = %v, want %v", err, archive.ErrAccountChanged)
	}
	for _, account := range []string{email, "other@example.com"} {
		bench.account.Switch(account)
		if listed := bench.archived(t); len(listed) != 0 {
			t.Errorf("%s has %+v, want nothing saved", account, listed)
		}
	}
}

func TestRefreshLeavesACourseThatIsBeingSent(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	bench.write(t, "go/"+intro+"/new.txt", "new")
	bench.vault.BeforePut(waitForStop)
	bench.start(t, "go", intro)
	bench.vault.SetCatalog(bench.courseID, "")
	if err := bench.service.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if _, isListed := bench.archived(t)["go"]; !isListed {
		t.Error("the course being sent was forgotten")
	}
}
