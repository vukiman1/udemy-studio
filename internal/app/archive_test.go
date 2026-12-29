package app

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/archive/archivetest"
	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
	"github.com/vukiman1/udemy-studio/internal/publish"
	"github.com/vukiman1/udemy-studio/internal/search"
	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/translate"
)

const (
	archivedChapter  = "01 - Intro"
	archivedManifest = `{"format":1,"title":"Go","lectures":[{"udemy_id":42,"class":"lecture","chapter_dir":"01 - Intro","file":"001 Start.mp4"}]}`
	transferLimit    = 5 * time.Second
	transferStep     = 5 * time.Millisecond
)

func awaitTransfer(t *testing.T, service *archive.Service, courseID string) {
	t.Helper()
	for deadline := time.Now().Add(transferLimit); time.Now().Before(deadline); time.Sleep(transferStep) {
		run := service.Runs()[0]
		if run.State.IsActive() {
			continue
		}
		if run.State != archive.StateDone || run.CourseID != courseID {
			t.Fatalf("run = %+v, want it done", run)
		}
		return
	}
	t.Fatal("the transfer did not end")
}

var errJobRefused = errors.New("the job reached the store")

type refusingJobStore struct{}

func (refusingJobStore) Save(context.Context, jobs.Job) error { return errJobRefused }

func (refusingJobStore) List(context.Context) ([]jobs.Job, error) { return nil, nil }

func TestWorkCannotStartInTheMiddleOfARemoval(t *testing.T) {
	t.Parallel()
	const video = "go/" + archivedChapter + "/001 Start.mp4"
	files := fstest.MapFS{"go/" + library.ManifestFile: {Data: []byte(archivedManifest)}, video: {Data: []byte("video")}}
	catalog, err := library.NewCatalog(files)
	if err != nil {
		t.Fatal(err)
	}
	courseID, logger := catalog.Current().Courses[0].ID, slog.New(slog.DiscardHandler)
	var gate sync.RWMutex
	compression := transcode.NewService(transcode.Deps{Catalog: catalog, Logger: logger, StartGate: gate.RLocker()})
	translation := translate.NewQueue(translate.QueueDeps{Catalog: catalog, Media: files, Logger: logger, StartGate: gate.RLocker()})
	publishing := publish.NewService(publish.Deps{Catalog: catalog, Files: files, Logger: logger, StartGate: gate.RLocker()})
	downloads := jobs.NewManager(jobs.Deps{Store: refusingJobStore{}, Logger: logger, Now: time.Now, StartGate: gate.RLocker()})
	starts := map[string]struct {
		start func() error
		want  error
	}{
		"compression": {func() error {
			_, err := compression.Start(t.Context(), courseID, []string{archivedChapter})
			return err
		}, transcode.ErrCourseNotFound},
		"translation": {func() error { _, err := translation.Start(t.Context(), courseID); return err }, translate.ErrCourseNotFound},
		"publishing":  {func() error { _, err := publishing.Start(t.Context(), courseID, []string{archivedChapter}); return err }, publish.ErrCourseNotFound},
		"download": {func() error {
			_, err := downloads.Submit(t.Context(), jobs.Request{CourseURL: "https://www.udemy.com/course/go/"})
			return err
		}, errJobRefused},
	}
	gate.Lock()
	results := map[string]chan error{}
	for name, work := range starts {
		result := make(chan error, 1)
		results[name] = result
		go func() { result <- work.start() }()
	}
	time.Sleep(20 * transferStep)
	for name, result := range results {
		if len(result) != 0 {
			t.Errorf("%s started while files were being removed: %v", name, <-result)
		}
	}
	delete(files, video)
	if err := catalog.Rescan(); err != nil {
		t.Fatal(err)
	}
	gate.Unlock()
	for name, work := range starts {
		if err := <-results[name]; !errors.Is(err, work.want) {
			t.Errorf("%s after the removal = %v, want %v", name, err, work.want)
		}
	}
}

func TestProgressSurvivesArchiveAndDownload(t *testing.T) {
	t.Parallel()
	dir, logger := t.TempDir(), slog.New(slog.DiscardHandler)
	writeCourse := func(path, content string) {
		full := filepath.Join(dir, "go", path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCourse(library.ManifestFile, archivedManifest)
	writeCourse(archivedChapter+"/001 Start.mp4", "video")
	media, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = media.Close() })
	database, err := openDatabase(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	catalog, err := library.NewCatalog(media.FS())
	if err != nil {
		t.Fatal(err)
	}
	refresher := libraryRefresher{
		catalog:  catalog,
		media:    media.FS(),
		progress: progress.NewService(sqlite.NewProgressStore(database), time.Now),
		notes:    notes.NewService(sqlite.NewNotesStore(database), time.Now),
		search:   search.NewService(sqlite.NewCueIndex(database), logger),
		logger:   logger,
	}
	service := archive.NewService(archive.Deps{
		Catalog:            catalog,
		Files:              media.FS(),
		Local:              media,
		Vault:              archivetest.NewVault(),
		Store:              sqlite.NewArchiveStore(database),
		Account:            archivetest.NewAccount("learner@example.com", 1<<30),
		BusyWith:           func(string) string { return "" },
		Now:                time.Now,
		Logger:             logger,
		LocalFreeBytes:     func() (int64, error) { return 1 << 40, nil },
		AfterChapter:       refresher.afterChapterDownloaded,
		AfterLibraryChange: refresher.afterLibraryChanged,
	})
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = service.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	course := catalog.Current().Courses[0]
	before := course.Chapters[0].Lectures[0]
	if _, err := refresher.progress.Save(t.Context(), progress.Report{LectureKey: before.Key, PositionSeconds: 40, DurationSeconds: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := refresher.notes.Add(t.Context(), before.Key, 12, "remember this"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(t.Context(), course.ID, []string{archivedChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	awaitTransfer(t, service, course.ID)
	if err := os.RemoveAll(filepath.Join(dir, "go")); err != nil {
		t.Fatal(err)
	}
	if err := refresher.afterLibraryChanged(t.Context()); err != nil || len(catalog.Current().Courses) != 0 {
		t.Fatalf("rescan = %v with %d courses, want none", err, len(catalog.Current().Courses))
	}
	if _, err := service.StartDownload(t.Context(), course.ID, []string{archivedChapter}); err != nil {
		t.Fatalf("StartDownload: %v", err)
	}
	awaitTransfer(t, service, course.ID)

	after := catalog.Current().Courses[0].Chapters[0].Lectures[0]
	if after.Key != before.Key || after.ID != before.ID {
		t.Fatalf("lecture = %s %s, want %s %s", after.ID, after.Key, before.ID, before.Key)
	}
	saved, err := refresher.progress.All(t.Context())
	if err != nil || saved[after.Key].PositionSeconds != 40 {
		t.Errorf("progress = %+v, %v; want 40 seconds", saved, err)
	}
	kept, err := refresher.notes.ForLecture(t.Context(), after.Key)
	if err != nil || len(kept) != 1 {
		t.Errorf("notes = %+v, %v; want the one note", kept, err)
	}
	info, err := media.Stat("go/" + archivedChapter + "/001 Start.mp4")
	if err != nil || info.Mode().Perm() != fs.FileMode(0o644) {
		t.Errorf("downloaded file = %v, %v; want it readable like other library files", info, err)
	}
}
