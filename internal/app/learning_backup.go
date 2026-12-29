package app

import (
	"database/sql"
	"log/slog"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/googledrive"
	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/library"
)

func newLearningBackup(google *googleaccount.Service, database *sql.DB, catalog *library.Catalog, logger *slog.Logger) *learningbackup.Service {
	return learningbackup.NewService(learningbackup.Deps{
		Account:       google,
		Vault:         googledrive.NewBackupVault(googledrive.GoogleEndpoints, google),
		Learning:      sqlite.NewLearningStore(database),
		Installations: sqlite.NewInstallationStore(database),
		KeyRenames:    func() map[string]string { return catalog.Current().KeyRenames() },
		Now:           time.Now,
		Logger:        logger,
	})
}
