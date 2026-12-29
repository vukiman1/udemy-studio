package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/learningbackup/learningbackuptest"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

func newBackupTestApp(t *testing.T, vault *learningbackuptest.Vault) testApp {
	t.Helper()
	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return newTestAppWithDeps(t, libraryFixture, func(deps *Deps) {
		deps.Progress = progress.NewService(sqlite.NewProgressStore(database), time.Now)
		deps.Notes = notes.NewService(sqlite.NewNotesStore(database), time.Now)
		deps.LearningBackup = learningbackup.NewService(learningbackup.Deps{
			Account:       learningbackuptest.NewAccount("learner@example.com"),
			Vault:         vault,
			Learning:      sqlite.NewLearningStore(database),
			Installations: sqlite.NewInstallationStore(database),
			KeyRenames:    deps.Catalog.Current().KeyRenames,
			Now:           time.Now,
			Logger:        slog.New(slog.DiscardHandler),
		})
	})
}

func decoded[T any](t *testing.T, result response) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(result.body, &value); result.status != http.StatusOK || err != nil {
		t.Fatalf("status = %d, body = %s, %v", result.status, result.body, err)
	}
	return value
}

func TestRestoringABackupBringsBackProgressAndNotes(t *testing.T) {
	vault := &learningbackuptest.Vault{}
	app := newBackupTestApp(t, vault)
	lecture, _ := app.library.Lecture(app.lectureID(t, 1))
	studiedAt := time.Date(2026, 12, 28, 16, 10, 0, 0, time.UTC)
	content, err := learningbackup.Encode(learningbackup.Snapshot{
		Progress: []progress.Record{{LectureKey: lecture.Key, PositionSeconds: 3, DurationSeconds: 3, CompletedAt: &studiedAt, UpdatedAt: studiedAt}},
		Notes:    []notes.Note{{LectureKey: lecture.Key, AtSeconds: 1, Body: "SYN", CreatedAt: studiedAt, UpdatedAt: studiedAt}},
	})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	vault.Add(learningbackup.Draft{InstallationID: "OTHER", Content: content, Lectures: 1, Notes: 1})

	backups := decoded[[]gen.LearningBackup](t, app.do(t, http.MethodGet, "/api/google/backups", nil))
	if len(backups) != 1 || !backups[0].IsSuggested || backups[0].IsThisInstallation || backups[0].Lectures != 1 {
		t.Fatalf("backups = %+v, want the other installation's one suggested", backups)
	}
	restored := decoded[gen.RestoredLearning](t, app.do(t, http.MethodPost, "/api/google/backups/"+backups[0].Id+"/restore", nil))
	if restored != (gen.RestoredLearning{Lectures: 1, Notes: 1}) {
		t.Errorf("restored = %+v, want one lecture and one note", restored)
	}
	history := decoded[[]gen.HistoryEntry](t, app.do(t, http.MethodGet, "/api/history", nil))
	if len(history) != 1 {
		t.Errorf("history = %+v, want the restored lecture", history)
	}
	written := decoded[[]gen.Note](t, app.do(t, http.MethodGet, "/api/lectures/"+app.lectureID(t, 1)+"/notes", nil))
	if len(written) != 1 || written[0].Body != "SYN" {
		t.Errorf("notes = %+v, want the restored one", written)
	}
}

func TestBackupErrorsHaveTheirOwnStatus(t *testing.T) {
	vault := &learningbackuptest.Vault{}
	app := newBackupTestApp(t, vault)
	broken := vault.Add(learningbackup.Draft{InstallationID: "OTHER", Content: []byte("{"), Lectures: 1})
	restore := func(id string) response { return app.do(t, http.MethodPost, "/api/google/backups/"+id+"/restore", nil) }
	assertProblem(t, restore(broken.ID), http.StatusUnprocessableEntity)
	assertProblem(t, restore("no-such-file"), http.StatusNotFound)
	vault.Fail(googleaccount.ErrNotSignedIn)
	assertProblem(t, restore(broken.ID), http.StatusConflict)
	assertProblem(t, app.do(t, http.MethodGet, "/api/google/backups", nil), http.StatusConflict)
	vault.Fail(googleaccount.ErrUnreachable)
	assertProblem(t, restore(broken.ID), http.StatusBadGateway)
}
