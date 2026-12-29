package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/archive/archivetest"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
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
}

func newArchiveTestApp(t *testing.T) *archiveTestApp {
	t.Helper()
	app := &archiveTestApp{vault: archivetest.NewVault(), account: archivetest.NewAccount("learner@example.com", archiveFreeBytes)}
	media := fstest.MapFS{}
	for path, content := range libraryFixture {
		media[path] = &fstest.MapFile{Data: []byte(content)}
	}
	app.testApp = newTestAppWithDeps(t, libraryFixture, func(deps *Deps) {
		deps.Archive = archive.NewService(archive.Deps{
			Catalog:  deps.Catalog,
			Files:    media,
			Vault:    app.vault,
			Store:    archivetest.NewStore(),
			Account:  app.account,
			BusyWith: func(string) string { return app.busyWith },
			Now:      time.Now,
			Logger:   slog.New(slog.DiscardHandler),

			LocalFreeBytes: func() (int64, error) { return 1 << 40, nil },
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
	var run gen.ArchiveRun
	for deadline := time.Now().Add(archiveWaitLimit); time.Now().Before(deadline); time.Sleep(archiveWaitStep) {
		run = decoded[[]gen.ArchiveRun](t, app.do(t, http.MethodGet, "/api/archive/runs", nil))[0]
		if run.State != gen.ArchiveRunStateQueued && run.State != gen.ArchiveRunStateRunning {
			break
		}
	}
	if run.State != gen.ArchiveRunStateDone || run.SentFiles != run.TotalFiles {
		t.Fatalf("run = %+v, want every file sent", run)
	}
	archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil))
	want := []gen.ArchivedCourse{{CourseId: app.courseID, ArchivedChapters: 1, TotalChapters: len(before.Chapters)}}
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
	app.busyWith = "it is being compressed"
	assertProblem(t, app.start(t, chapter), http.StatusConflict)
	app.busyWith = ""
	app.vault.SetCatalog(app.courseID, "{")
	assertProblem(t, app.plan(t, app.courseID), http.StatusUnprocessableEntity)
	assertProblem(t, app.start(t, chapter), http.StatusUnprocessableEntity)
	app.vault.Fail(googleaccount.ErrUnreachable)
	assertProblem(t, app.plan(t, app.courseID), http.StatusBadGateway)
	app.account.Switch("")
	assertProblem(t, app.plan(t, app.courseID), http.StatusConflict)
	if archived := decoded[[]gen.ArchivedCourse](t, app.do(t, http.MethodGet, "/api/archive", nil)); len(archived) != 0 {
		t.Errorf("archived = %+v while signed out, want none", archived)
	}
}
