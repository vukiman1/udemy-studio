package archive_test

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/archive/archivetest"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/library"
)

const (
	email     = "learner@example.com"
	freeBytes = 1000
	intro     = "01 - Intro"
	deep      = "02 - Deep"
	waitLimit = 5 * time.Second
	waitStep  = 5 * time.Millisecond
)

type bench struct {
	media   fstest.MapFS
	catalog *library.Catalog
	vault   *archivetest.Vault
	account *archivetest.Account
	service *archive.Service
	busy    string
	gate    sync.RWMutex

	localFree int64
	refreshed []string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	bench := &bench{
		media: fstest.MapFS{
			"go/.course.json":                {Data: []byte(`{"format":1,"lectures":[]}`)},
			"go/" + intro + "/001 - A.mp4":   {Data: []byte("video a")},
			"go/" + intro + "/002 - B.mp4":   {Data: []byte("video b")},
			"go/" + deep + "/003 - C.mp4":    {Data: []byte("video c")},
			"rust/" + intro + "/001 - R.mp4": {Data: []byte("video r")},
		},
		vault:   archivetest.NewVault(),
		account: archivetest.NewAccount(email, freeBytes),
	}
	bench.serve(t, bench.media, nil)
	return bench
}

func (bench *bench) serve(t *testing.T, files fs.FS, local archive.Local) {
	t.Helper()
	catalog, err := library.NewCatalog(files)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	bench.catalog = catalog
	bench.service = archive.NewService(archive.Deps{
		Catalog:        catalog,
		Files:          files,
		Local:          local,
		Vault:          bench.vault,
		Store:          archivetest.NewStore(),
		Account:        bench.account,
		BusyWith:       func(string) string { return bench.busy },
		FileGate:       &bench.gate,
		RetryDelays:    []time.Duration{time.Millisecond, time.Millisecond},
		Now:            func() time.Time { return time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC) },
		Logger:         slog.New(slog.DiscardHandler),
		LocalFreeBytes: func() (int64, error) { return bench.localFree, nil },
		AfterChapter: func(context.Context) error {
			bench.refreshed = append(bench.refreshed, "chapter")
			return catalog.Rescan()
		},
		AfterLibraryChange: func(context.Context) error {
			bench.refreshed = append(bench.refreshed, "download")
			return catalog.Rescan()
		},
	})
}

func (bench *bench) work(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = bench.service.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})
}

func (bench *bench) courseID(t *testing.T, dir string) string {
	t.Helper()
	for _, course := range bench.catalog.Current().Courses {
		if course.Dir == dir {
			return course.ID
		}
	}
	t.Fatalf("no course in %s", dir)
	return ""
}

func (bench *bench) start(t *testing.T, dir string, chapters ...string) string {
	t.Helper()
	courseID := bench.courseID(t, dir)
	if _, err := bench.service.Start(t.Context(), courseID, chapters); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return courseID
}

func (bench *bench) send(t *testing.T, dir string, chapters ...string) archive.Run {
	t.Helper()
	return bench.await(t, bench.start(t, dir, chapters...))
}

func (bench *bench) await(t *testing.T, courseID string) archive.Run {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if run := bench.run(courseID); !run.State.IsActive() {
			return run
		}
	}
	t.Fatalf("the run did not end: %+v", bench.run(courseID))
	return archive.Run{}
}

func (bench *bench) run(courseID string) archive.Run {
	for _, run := range bench.service.Runs() {
		if run.CourseID == courseID {
			return run
		}
	}
	return archive.Run{}
}

func (bench *bench) archivedChapters(t *testing.T, courseID string) []string {
	t.Helper()
	plan, err := bench.service.Plan(t.Context(), courseID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	var archived []string
	for _, chapter := range plan.Chapters {
		if chapter.IsArchived {
			archived = append(archived, chapter.Dir)
		}
	}
	return archived
}

func TestSecondRunSendsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	first := bench.send(t, "go", intro, deep)
	if first.State != archive.StateDone || first.SentFiles != 4 || first.SentBytes != first.TotalBytes {
		t.Fatalf("first run = %+v, want all 4 files sent", first)
	}
	bench.media["go/"+intro+"/001 - A.mp4"] = &fstest.MapFile{Data: []byte("smaller"), ModTime: time.Now()}
	second := bench.send(t, "go", intro, deep)
	if second.SentFiles != 1 || second.SkippedFiles != 3 || second.SentBytes != second.TotalBytes {
		t.Errorf("second run = %+v, want only the changed video sent", second)
	}
	if content := bench.vault.Content(intro + "/001 - A.mp4"); content != "smaller" || len(bench.vault.Paths()) != 4 {
		t.Errorf("Drive holds %q in %v", content, bench.vault.Paths())
	}
	summaries, err := bench.service.Archived(t.Context())
	want := []archive.Summary{{CourseID: first.CourseID, Title: "go", SizeBytes: 21, ArchivedChapters: 2, TotalChapters: 2, IsHere: true}}
	if diff := cmp.Diff(want, summaries); diff != "" || err != nil {
		t.Errorf("Archived: %v (-want +got):\n%s", err, diff)
	}
}

func TestStoppedRunKeepsFinishedChapters(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	reached := make(chan struct{})
	bench.vault.BeforePut(func(ctx context.Context, path string) error {
		if !strings.HasPrefix(path, deep) {
			return nil
		}
		close(reached)
		<-ctx.Done()
		return ctx.Err()
	})
	courseID := bench.start(t, "go", intro, deep)
	<-reached
	if err := bench.service.Cancel(courseID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if stopped := bench.await(t, courseID); stopped.State != archive.StateCancelled {
		t.Errorf("run = %+v, want cancelled", stopped)
	}
	if diff := cmp.Diff([]string{intro}, bench.archivedChapters(t, courseID)); diff != "" {
		t.Errorf("archived chapters (-want +got):\n%s", diff)
	}
	bench.vault.BeforePut(nil)
	if resumed := bench.send(t, "go", intro, deep); resumed.SentFiles != 1 || resumed.SkippedFiles != 3 {
		t.Errorf("resumed run = %+v, want only the missing video sent", resumed)
	}
}

func TestFileChangedWhileSendingIsNeverTakenForTheNewOne(t *testing.T) {
	t.Parallel()
	video := intro + "/001 - A.mp4"
	for name, testCase := range map[string]struct {
		before, after int
		wantState     archive.State
		wantChapter   archive.ChapterPlan
	}{
		"changed before it was read": {1, 0, archive.StateDone, archive.ChapterPlan{IsArchived: true}},
		"changed after it was read":  {0, 1, archive.StateDone, archive.ChapterPlan{IsArchived: true, HasChanges: true}},
		"keeps on changing":          {10, 10, archive.StateFailed, archive.ChapterPlan{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := newBench(t)
			bench.work(t)
			change := func(path string, left *int) {
				if path == video && *left > 0 {
					*left--
					bench.media["go/"+video].Data[0]++
					bench.media["go/"+video].ModTime = bench.media["go/"+video].ModTime.Add(time.Second)
				}
			}
			bench.vault.BeforePut(func(_ context.Context, path string) error {
				change(path, &testCase.before)
				return nil
			})
			bench.vault.AfterPut(func(path string) { change(path, &testCase.after) })
			run := bench.send(t, "go", intro)
			if run.State != testCase.wantState {
				t.Fatalf("run = %+v, want %s", run, testCase.wantState)
			}
			plan, err := bench.service.Plan(t.Context(), run.CourseID)
			if err != nil {
				t.Fatalf("Plan: %v", err)
			}
			got := archive.ChapterPlan{IsArchived: plan.Chapters[0].IsArchived, HasChanges: plan.Chapters[0].HasChanges}
			if got != testCase.wantChapter {
				t.Errorf("chapter = %+v, want %+v", got, testCase.wantChapter)
			}
		})
	}
}

func TestArchivingOneChapterLeavesTheOthersAlone(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	courseID := bench.courseID(t, "go")
	onlyOnDrive := bench.vault.Add(courseID, "00 - Gone/000 - Z.mp4", "video z")
	bench.vault.Add(courseID, "00 - Gone/stray.mp4", "stray")
	raw, err := archive.Catalog{Format: archive.CatalogFormat, Files: []archive.CatalogFile{onlyOnDrive}}.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	bench.vault.SetCatalog(courseID, string(raw))
	if run := bench.send(t, "go", deep); run.State != archive.StateDone {
		t.Fatalf("run = %+v", run)
	}
	catalog, err := archive.DecodeCatalog([]byte(bench.vault.Catalog(courseID)))
	if diff := cmp.Diff([]string{"00 - Gone", deep}, catalog.Chapters()); diff != "" || err != nil {
		t.Errorf("chapters in the catalog: %v (-want +got):\n%s", err, diff)
	}
	if trashed := bench.vault.Trashed(); len(trashed) != 0 {
		t.Errorf("trashed %v, want nothing", trashed)
	}
}

func TestChapterBrokenOnDriveStaysInTheCatalogOfAnotherChapter(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	courseID := bench.courseID(t, "go")
	kept := bench.vault.Add(courseID, "00 - Gone/000 - Z.mp4", "video z")
	missing := archive.CatalogFile{Path: "00 - Gone/001 - Y.mp4", SizeBytes: 7, MD5: "gone"}
	raw, err := archive.Catalog{Format: archive.CatalogFormat, Files: []archive.CatalogFile{kept, missing}}.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	bench.vault.SetCatalog(courseID, string(raw))
	bench.send(t, "go", deep)
	if catalog := bench.vault.Catalog(courseID); !strings.Contains(catalog, kept.Path) || !strings.Contains(catalog, missing.Path) {
		t.Errorf("the catalog forgot files of a chapter that was not sent: %s", catalog)
	}
}

func TestRenamedFileReplacesTheOldOne(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	bench.send(t, "go", intro)
	bench.media["go/"+intro+"/003 - B.mp4"] = bench.media["go/"+intro+"/002 - B.mp4"]
	delete(bench.media, "go/"+intro+"/002 - B.mp4")
	bench.send(t, "go", intro)
	if diff := cmp.Diff([]string{intro + "/002 - B.mp4"}, bench.vault.Trashed()); diff != "" {
		t.Errorf("trashed (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{".course.json", intro + "/001 - A.mp4", intro + "/003 - B.mp4"}, bench.vault.Paths()); diff != "" {
		t.Errorf("on Drive (-want +got):\n%s", diff)
	}
}

func TestUnreadableCatalogStopsBeforeAnythingIsSent(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.vault.SetCatalog(bench.courseID(t, "go"), `{"format":2}`)
	_, err := bench.service.Start(t.Context(), bench.courseID(t, "go"), []string{intro})
	if !errors.Is(err, archive.ErrNewerCatalog) || len(bench.vault.Paths()) != 0 {
		t.Errorf("Start = %v with %v on Drive", err, bench.vault.Paths())
	}
}

func TestStartIsRefusedWhenItCannotSucceed(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		prepare  func(bench *bench)
		chapters []string
		want     error
	}{
		"busy course":     {func(bench *bench) { bench.busy = "being compressed" }, []string{intro}, archive.ErrCourseBusy},
		"full Drive":      {func(bench *bench) { bench.media["go/"+intro+"/001 - A.mp4"].Data = make([]byte, freeBytes+1) }, []string{intro}, googleaccount.ErrDriveFull},
		"signed out":      {func(bench *bench) { bench.account.Switch("") }, []string{intro}, googleaccount.ErrNotSignedIn},
		"no chapters":     {func(*bench) {}, nil, archive.ErrNoChapters},
		"unknown chapter": {func(*bench) {}, []string{"99 - Nope"}, archive.ErrUnknownChapter},
	}
	for name, testCase := range cases {
		bench := newBench(t)
		testCase.prepare(bench)
		if _, err := bench.service.Start(t.Context(), bench.courseID(t, "go"), testCase.chapters); !errors.Is(err, testCase.want) {
			t.Errorf("%s: Start = %v, want %v", name, err, testCase.want)
		}
	}
}

func TestSwitchingAccountsStopsTheRun(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	bench.vault.BeforePut(func(_ context.Context, path string) error {
		if strings.HasPrefix(path, intro) {
			bench.account.Switch("other@example.com")
		}
		return nil
	})
	run := bench.send(t, "go", intro, deep)
	if run.State != archive.StateFailed || bench.vault.Content(deep+"/003 - C.mp4") != "" {
		t.Errorf("run = %+v, Drive holds %v; want it stopped before the next chapter", run, bench.vault.Paths())
	}
}

func TestCoursesWaitTheirTurn(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	release := make(chan struct{})
	bench.vault.BeforePut(func(context.Context, string) error {
		<-release
		return nil
	})
	bench.work(t)
	first := bench.start(t, "go", intro)
	second := bench.start(t, "rust", intro)
	if state := bench.run(second).State; state != archive.StateQueued {
		t.Errorf("second course is %s, want queued", state)
	}
	if _, err := bench.service.Start(t.Context(), second, []string{intro}); !errors.Is(err, archive.ErrAlreadyQueued) {
		t.Errorf("starting it again = %v, want %v", err, archive.ErrAlreadyQueued)
	}
	if err := bench.service.Cancel(second); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	close(release)
	if run := bench.await(t, first); run.State != archive.StateDone {
		t.Errorf("first run = %+v", run)
	}
	if bench.run(second).State != archive.StateCancelled || bench.vault.Content(intro+"/001 - R.mp4") != "" {
		t.Errorf("the cancelled course was sent")
	}
}

func TestUnfinishedDownloadIsNotSent(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.media["go/"+intro+"/001 - A.mp4.aria2"] = &fstest.MapFile{Data: []byte("control")}
	if _, err := bench.service.Start(t.Context(), bench.courseID(t, "go"), []string{intro}); !errors.Is(err, archive.ErrUnfinishedDownload) {
		t.Errorf("Start = %v, want %v", err, archive.ErrUnfinishedDownload)
	}
	bench.work(t)
	if run := bench.send(t, "go", deep); run.State != archive.StateDone {
		t.Errorf("another chapter: run = %+v, want done", run)
	}
}

func TestDownloadInterruptedWhileWaitingIsNotSent(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	courseID := bench.start(t, "go", intro)
	bench.media["go/"+intro+"/001 - A.mp4.aria2"] = &fstest.MapFile{Data: []byte("control")}
	bench.work(t)
	if run := bench.await(t, courseID); run.State != archive.StateFailed || len(bench.vault.Paths()) != 0 {
		t.Errorf("run = %+v with %v on Drive, want nothing sent", run, bench.vault.Paths())
	}
}

func TestFileLostHereStaysOnDrive(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	bench.send(t, "go", intro)
	delete(bench.media, "go/"+intro+"/002 - B.mp4")
	run := bench.send(t, "go", intro)
	if trashed := bench.vault.Trashed(); run.State != archive.StateDone || len(trashed) != 0 {
		t.Errorf("run = %+v, trashed %v; want the only copy kept", run, trashed)
	}
	if catalog := bench.vault.Catalog(run.CourseID); !strings.Contains(catalog, "002 - B.mp4") {
		t.Errorf("the catalog forgot the file kept on Drive: %s", catalog)
	}
}

func TestOutageIsWaitedOut(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		failures  int
		wantState archive.State
	}{
		"Drive comes back": {2, archive.StateDone},
		"Drive stays away": {100, archive.StateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := newBench(t)
			failures := 0
			bench.vault.BeforePut(func(_ context.Context, path string) error {
				if strings.HasPrefix(path, deep) && failures < testCase.failures {
					failures++
					return googleaccount.ErrUnreachable
				}
				return nil
			})
			bench.work(t)
			run := bench.send(t, "go", intro, deep)
			if run.State != testCase.wantState {
				t.Fatalf("run = %+v, want %s", run, testCase.wantState)
			}
			if isDone := run.State == archive.StateDone; isDone && (run.SentFiles+run.SkippedFiles != run.TotalFiles || run.Failure != "") {
				t.Errorf("run = %+v, want every file counted once and no failure left", run)
			}
		})
	}
}

func TestChapterHalfReplacedWhenStoppedIsNotArchived(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.work(t)
	courseID := bench.send(t, "go", intro).CourseID
	for _, video := range []string{"/001 - A.mp4", "/002 - B.mp4"} {
		bench.media["go/"+intro+video] = &fstest.MapFile{Data: []byte("compressed" + video), ModTime: time.Now()}
	}
	replaced := make(chan struct{})
	bench.vault.BeforePut(func(ctx context.Context, path string) error {
		if strings.HasSuffix(path, "B.mp4") {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	})
	bench.vault.AfterPut(func(string) { close(replaced) })
	bench.start(t, "go", intro)
	<-replaced
	if err := bench.service.Cancel(courseID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	bench.await(t, courseID)
	if summaries, err := bench.service.Archived(t.Context()); len(summaries) != 0 || err != nil {
		t.Errorf("Archived = %+v, %v; want none", summaries, err)
	}
}

func TestCourseThatGotBusyWhileWaitingIsNotSent(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	reached, release := make(chan struct{}, 10), make(chan struct{})
	bench.vault.BeforePut(func(context.Context, string) error {
		reached <- struct{}{}
		<-release
		return nil
	})
	bench.work(t)
	bench.start(t, "go", intro)
	<-reached
	waiting := bench.start(t, "rust", intro)
	bench.busy = "it is being compressed"
	close(release)
	if run := bench.await(t, waiting); run.State != archive.StateFailed || !strings.Contains(run.Failure, bench.busy) {
		t.Errorf("run = %+v, want it refused as busy", run)
	}
}

func (bench *bench) editCatalog(t *testing.T, courseID string, change func(catalog archive.Catalog) archive.Catalog) {
	t.Helper()
	catalog := archive.Catalog{Format: archive.CatalogFormat}
	if raw := bench.vault.Catalog(courseID); raw != "" {
		var err error
		if catalog, err = archive.DecodeCatalog([]byte(raw)); err != nil {
			t.Errorf("DecodeCatalog: %v", err)
		}
	}
	raw, err := change(catalog).Encode()
	if err != nil {
		t.Errorf("Encode: %v", err)
	}
	bench.vault.SetCatalog(courseID, string(raw))
}

func TestChaptersSentByAnotherAppStayInTheCatalog(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		chapter      string
		wantState    archive.State
		wantChapters []string
	}{
		"another chapter":  {deep, archive.StateDone, []string{intro, deep}},
		"the same chapter": {intro, archive.StateFailed, []string{intro}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := newBench(t)
			courseID := bench.courseID(t, "go")
			theirs := bench.vault.Add(courseID, testCase.chapter+"/009 - Theirs.mp4", "sent by the other app")
			bench.vault.AfterPut(func(path string) {
				if path != intro+"/001 - A.mp4" {
					return
				}
				bench.editCatalog(t, courseID, func(catalog archive.Catalog) archive.Catalog {
					return catalog.WithChapter(testCase.chapter, []archive.CatalogFile{theirs}, time.Time{})
				})
			})
			bench.work(t)
			run := bench.send(t, "go", intro)
			if run.State != testCase.wantState {
				t.Fatalf("run = %+v, want %s", run, testCase.wantState)
			}
			if run.State == archive.StateFailed && !strings.Contains(run.Failure, archive.ErrCatalogChanged.Error()) {
				t.Errorf("failure = %q, want %q", run.Failure, archive.ErrCatalogChanged)
			}
			catalog, err := archive.DecodeCatalog([]byte(bench.vault.Catalog(courseID)))
			if err != nil {
				t.Fatalf("DecodeCatalog: %v", err)
			}
			if diff := cmp.Diff(testCase.wantChapters, catalog.Chapters()); diff != "" {
				t.Errorf("chapters in the catalog (-want +got):\n%s", diff)
			}
			if !slices.Contains(catalog.Files, theirs) {
				t.Errorf("the catalog lost the file of the other app: %+v", catalog.Files)
			}
		})
	}
}

func TestCatalogMissingDuringASendIsNotReplaced(t *testing.T) {
	t.Parallel()
	bench := newDownloadBench(t)
	bench.work(t)
	bench.send(t, "go", deep)
	bench.vault.AfterPut(func(string) { bench.vault.SetCatalog(bench.courseID, "") })
	run := bench.send(t, "go", intro)
	if run.State != archive.StateFailed || !strings.Contains(run.Failure, archive.ErrCatalogChanged.Error()) {
		t.Errorf("run = %+v, want %q", run, archive.ErrCatalogChanged)
	}
	if written := bench.vault.Catalog(bench.courseID); written != "" {
		t.Errorf("a catalog without the other chapters was written: %s", written)
	}
}
