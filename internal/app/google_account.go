package app

import (
	"database/sql"
	"log/slog"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/googledrive"
	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/sealedbox"
)

func newGoogleAccount(client googledrive.Client, box *sealedbox.Box, database *sql.DB, logger *slog.Logger) *googleaccount.Service {
	deps := googleaccount.Deps{Sessions: sqlite.NewGoogleSessionStore(database, box), Now: time.Now, Logger: logger}
	if client.ID != "" {
		deps.Provider = googledrive.New(client, googledrive.GoogleEndpoints)
	}
	return googleaccount.NewService(deps)
}
