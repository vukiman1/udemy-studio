package sqlite

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/sealedbox"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const storedRefreshToken = "google-refresh-not-a-real-token" //nolint:gosec // reason: fake token proving it is not stored readable

func TestGoogleSessionIsStoredSealedAndReadsBack(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := sealedbox.LoadOrCreate(filepath.Join(t.TempDir(), "settings.key"))
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	store := NewGoogleSessionStore(database, box)
	saved := googleaccount.Session{RefreshToken: secret.New(storedRefreshToken), Email: "learner@example.com"}
	if err := store.Save(t.Context(), saved); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := gen.New(database).GetSetting(t.Context(), googleSessionSetting)
	if err != nil || strings.Contains(raw, storedRefreshToken) || strings.Contains(raw, saved.Email) {
		t.Errorf("stored row = %q, %v; want it sealed", raw, err)
	}
	if loaded, found, err := store.Load(t.Context()); err != nil || !found || loaded != saved {
		t.Errorf("Load = %+v, %v, %v", loaded, found, err)
	}
	if err := store.Delete(t.Context()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, found, _ := store.Load(t.Context()); found {
		t.Error("session still found after Delete")
	}
}
