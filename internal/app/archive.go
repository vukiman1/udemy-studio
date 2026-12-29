package app

import (
	"database/sql"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/googledrive"
	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/platform/diskspace"
	"github.com/vukiman1/udemy-studio/internal/publish"
	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/translate"
)

var archiveRetryDelays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour}

type courseWork struct {
	downloads   *jobs.Manager
	compression *transcode.Service
	translation *translate.Queue
	publishing  *publish.Service
}

func newArchive(google *googleaccount.Service, drive *googledrive.Files, database *sql.DB, media *os.Root, refresher libraryRefresher, work courseWork, fileGate archive.FileGate, logger *slog.Logger) *archive.Service {
	return archive.NewService(archive.Deps{
		Catalog:     refresher.catalog,
		Files:       media.FS(),
		Local:       media,
		Vault:       googledrive.NewCourseVault(drive),
		Store:       sqlite.NewArchiveStore(database),
		Account:     google,
		BusyWith:    work.busyWith,
		FileGate:    fileGate,
		RetryDelays: archiveRetryDelays,
		Now:         time.Now,
		Logger:      logger,

		LocalFreeBytes:     func() (int64, error) { return diskspace.Free(media.Name()) },
		AfterChapter:       refresher.afterChapterDownloaded,
		AfterLibraryChange: refresher.afterLibraryChanged,
	})
}

func (work courseWork) busyWith(courseID string) string {
	if work.isDownloading() {
		return "a download from Udemy is running"
	}
	if work.compression != nil {
		if run, found := work.compression.Status(courseID); found && run.State.IsActive() {
			return "it is being compressed"
		}
	}
	if run, found := work.translation.Status(courseID); found && run.State.IsActive() {
		return "it is being translated"
	}
	if run, found := work.publishing.Status(); found && run.CourseID == courseID && run.State == publish.StateRunning {
		return "it is being published to R2"
	}
	return ""
}

func (work courseWork) isDownloading() bool {
	if work.downloads == nil {
		return false
	}
	return slices.ContainsFunc(work.downloads.List(), func(job jobs.Job) bool { return !job.Status.IsFinished() })
}
