package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/archive/archivetest"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

const (
	archiveWaitLimit = 5 * time.Second
	archiveWaitStep  = 5 * time.Millisecond
	archiveFreeBytes = 1 << 30
)

type archiveTestApp struct {
	testApp
	vault    *archivetest.Vault
	account  *archivetest.Account
	busyWith string
	courseID string
	dir      string
	catalog  *library.Catalog
}

func newArchiveTestApp(t *testing.T) *archiveTestApp {
	t.Helper()
	app := &archiveTestApp{vault: archivetest.NewVault(), account: archivetest.NewAccount("learner@example.com", archiveFreeBytes)}
	app.dir = t.TempDir()
	for path, content := range libraryFixture {
		writeFile(t, filepath.Join(app.dir, path), content)
	}
	media, err := os.OpenRoot(app.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = media.Close() })
	app.catalog, err = library.NewCatalog(media.FS())
	if err != nil {
		t.Fatal(err)
	}
	rescan := func(context.Context) error { return app.catalog.Rescan() }
	app.testApp = newTestAppWithDeps(t, libraryFixture, func(deps *Deps) {
		deps.Catalog, deps.Media = app.catalog, media.FS()
		deps.Archive = archive.NewService(archive.Deps{
			Catalog:  deps.Catalog,
			Files:    media.FS(),
			Local:    media,
			Vault:    app.vault,
			Store:    archivetest.NewStore(),
			Account:  app.account,
			BusyWith: func(string) string { return app.busyWith },
			Now:      time.Now,
			Logger:   slog.New(slog.DiscardHandler),

			LocalFreeBytes:     func() (int64, error) { return 1 << 40, nil },
			AfterChapter:       rescan,
			AfterLibraryChange: rescan,
		})
		ctx, cancel := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			_ = deps.Archive.Run(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			<-stopped
		})
	})
	app.courseID = app.library.Courses[0].ID
	return app
}

func (app *archiveTestApp) plan(t *testing.T, courseID string) response {
	t.Helper()
	return app.do(t, http.MethodGet, "/api/courses/"+url.PathEscape(courseID)+"/archive/plan", nil)
}

func (app *archiveTestApp) start(t *testing.T, chapters ...string) response {
	t.Helper()
	return app.do(t, http.MethodPost, "/api/courses/"+app.courseID+"/archive", gen.ArchiveRequest{Chapters: chapters})
}

func (app *archiveTestApp) download(t *testing.T, chapters ...string) response {
	t.Helper()
	return app.do(t, http.MethodPost, "/api/courses/"+app.courseID+"/archive/download", gen.ArchiveRequest{Chapters: chapters})
}

func (app *archiveTestApp) remove(t *testing.T, chapters ...string) response {
	t.Helper()
	return app.do(t, http.MethodPost, "/api/courses/"+app.courseID+"/archive/remove", gen.ArchiveRequest{Chapters: chapters})
}

func (app *archiveTestApp) await(t *testing.T) gen.ArchiveRun {
	t.Helper()
	var run gen.ArchiveRun
	for deadline := time.Now().Add(archiveWaitLimit); time.Now().Before(deadline); time.Sleep(archiveWaitStep) {
		run = decoded[[]gen.ArchiveRun](t, app.do(t, http.MethodGet, "/api/archive/runs", nil))[0]
		if run.State != gen.ArchiveRunStateQueued && run.State != gen.ArchiveRunStateRunning {
			break
		}
	}
	return run
}

func (app *archiveTestApp) removeChapter(t *testing.T, chapter string) {
	t.Helper()
	path := filepath.Join(app.dir, app.catalog.Current().Courses[0].Dir, chapter)
	if err := errors.Join(os.RemoveAll(path), app.catalog.Rescan()); err != nil {
		t.Fatal(err)
	}
}

func TestRemovingAChapterFreesItAndKeepsItOnDrive(t *testing.T) {
	t.Parallel()
	app := newArchiveTestApp(t)
	chapter := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID)).Chapters[0]
	app.start(t, chapter.Dir)
	app.await(t)
	removed := app.remove(t, chapter.Dir)
	if removed.status != http.StatusOK {
		t.Fatalf("remove = %d %s", removed.status, removed.body)
	}
	if diff := cmp.Diff(gen.ArchiveRemoval{Chapters: 1, FreedBytes: chapter.SizeBytes}, decoded[gen.ArchiveRemoval](t, removed)); diff != "" {
		t.Errorf("removal (-want +got):\n%s", diff)
	}
	plan := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID))
	if len(plan.Downloads) != 1 || plan.Downloads[0].Dir != chapter.Dir || plan.Downloads[0].MissingFiles != 0 {
		t.Errorf("downloads = %+v, want %s ready to come back", plan.Downloads, chapter.Dir)
	}
	if archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil)); len(archived) != 1 || archived[0].AwayChapters != 1 || archived[0].IsHere {
		t.Errorf("archived = %+v, want its only chapter away", archived)
	}
	app.vault.SetCatalog(app.courseID, "")
	if refreshed := app.do(t, http.MethodPost, "/api/archive/refresh", nil); refreshed.status != http.StatusNoContent {
		t.Fatalf("refresh = %d %s", refreshed.status, refreshed.body)
	}
	if archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil)); len(archived) != 0 {
		t.Errorf("archived = %+v after it left Drive, want none", archived)
	}
}

func TestDownloadingAChapterBringsItBack(t *testing.T) {
	t.Parallel()
	app := newArchiveTestApp(t)
	chapters := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID)).Chapters
	chapter := chapters[0].Dir
	app.start(t, chapter)
	app.await(t)
	app.removeChapter(t, chapter)
	plan := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID))
	if len(plan.Downloads) != 1 || plan.Downloads[0].Dir != chapter || plan.Downloads[0].SizeBytes != chapters[0].SizeBytes {
		t.Fatalf("downloads = %+v, want only %s", plan.Downloads, chapter)
	}
	if started := app.download(t, chapter); started.status != http.StatusAccepted {
		t.Fatalf("download = %d %s", started.status, started.body)
	}
	if run := app.await(t); run.State != gen.ArchiveRunStateDone || run.Direction != gen.Download {
		t.Fatalf("run = %+v, want a finished download", run)
	}
	if found := len(app.catalog.Current().Courses[0].Chapters); found != len(chapters) {
		t.Errorf("the course has %d chapters, want %d", found, len(chapters))
	}
}

func TestArchivingACourseShowsItOnDrive(t *testing.T) {
	t.Parallel()
	app := newArchiveTestApp(t)
	before := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID))
	if len(before.Chapters) == 0 || before.Chapters[0].Archived || before.FreeBytes == nil || *before.FreeBytes != archiveFreeBytes {
		t.Fatalf("plan = %+v, want nothing archived and the free space", before)
	}
	if started := app.start(t, before.Chapters[0].Dir); started.status != http.StatusAccepted {
		t.Fatalf("start = %d %s", started.status, started.body)
	}
	run := app.await(t)
	if run.State != gen.ArchiveRunStateDone || run.SentFiles != run.TotalFiles {
		t.Fatalf("run = %+v, want every file sent", run)
	}
	archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil))
	want := []gen.ArchivedCourse{{
		CourseId:         app.courseID,
		Title:            app.library.Courses[0].Title,
		SizeBytes:        before.Chapters[0].SizeBytes,
		ArchivedChapters: 1,
		TotalChapters:    len(before.Chapters),
		IsHere:           true,
	}}
	if diff := cmp.Diff(want, archived); diff != "" {
		t.Errorf("archived courses (-want +got):\n%s", diff)
	}
}

func TestArchiveErrorsHaveTheirOwnStatus(t *testing.T) {
	t.Parallel()
	app := newArchiveTestApp(t)
	chapter := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID)).Chapters[0].Dir
	assertProblem(t, app.plan(t, "no-such-course"), http.StatusNotFound)
	assertProblem(t, app.start(t, "99 - Nope"), http.StatusBadRequest)
	assertProblem(t, app.do(t, http.MethodDelete, "/api/courses/"+app.courseID+"/archive", nil), http.StatusConflict)
	assertProblem(t, app.download(t, chapter), http.StatusBadRequest)
	assertProblem(t, app.remove(t, "99 - Nope"), http.StatusBadRequest)
	assertProblem(t, app.remove(t, chapter), http.StatusConflict)
	app.vault.SetCatalog(app.courseID, `{"format":1,"files":[{"path":"77 - Lost/001.mp4","sizeBytes":5,"md5":"gone"}]}`)
	assertProblem(t, app.download(t, "77 - Lost"), http.StatusConflict)
	app.busyWith = "it is being compressed"
	assertProblem(t, app.start(t, chapter), http.StatusConflict)
	app.busyWith = ""
	app.vault.SetCatalog(app.courseID, "{")
	assertProblem(t, app.plan(t, app.courseID), http.StatusUnprocessableEntity)
	assertProblem(t, app.start(t, chapter), http.StatusUnprocessableEntity)
	assertProblem(t, app.remove(t, chapter), http.StatusUnprocessableEntity)
	app.vault.Fail(googleaccount.ErrUnreachable)
	assertProblem(t, app.plan(t, app.courseID), http.StatusBadGateway)
	assertProblem(t, app.remove(t, chapter), http.StatusBadGateway)
	assertProblem(t, app.do(t, http.MethodPost, "/api/archive/refresh", nil), http.StatusBadGateway)
	app.account.Switch("")
	assertProblem(t, app.do(t, http.MethodPost, "/api/archive/refresh", nil), http.StatusConflict)
	assertProblem(t, app.plan(t, app.courseID), http.StatusConflict)
	if archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil)); len(archived) != 0 {
		t.Errorf("archived = %+v while signed out, want none", archived)
	}
}

func TestACourseOnlyOnDriveStillShowsItsCover(t *testing.T) {
	t.Parallel()
	app := newArchiveTestApp(t)
	writeFile(t, filepath.Join(app.dir, app.catalog.Current().Courses[0].Dir, library.CoverFileName), "jpeg bytes")
	chapter := decoded[gen.ArchivePlan](t, app.plan(t, app.courseID)).Chapters[0].Dir
	app.start(t, chapter)
	app.await(t)
	app.removeChapter(t, chapter)
	archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil))
	if len(archived) != 1 || archived[0].IsHere || archived[0].CoverUrl == nil {
		t.Fatalf("archived = %+v, want one course only on Drive, with a cover", archived)
	}
	cover := app.do(t, http.MethodGet, *archived[0].CoverUrl, nil)
	if cover.status != http.StatusOK || cover.header.Get("Content-Type") != "image/jpeg" || string(cover.body) != "jpeg bytes" {
		t.Errorf("cover = %d %q %q", cover.status, cover.header.Get("Content-Type"), cover.body)
	}
	assertProblem(t, app.do(t, http.MethodGet, "/covers/unknown", nil), http.StatusNotFound)
}
