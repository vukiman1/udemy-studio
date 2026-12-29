package app

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/login"
	"github.com/vukiman1/udemy-studio/internal/platform/sealedbox"
	"github.com/vukiman1/udemy-studio/internal/savedcourse"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi"
)

const jobLogsDirName = "job-logs"

type DownloadOptions struct {
	Tools           ToolPaths
	OutputDir       string
	ChromeDataDir   string
	CaptionLanguage string
}

// canFindTools logs the first tool downloads cannot run, so jobs are not offered only to fail.
func (options DownloadOptions) canFindTools(logger *slog.Logger) bool {
	required := []struct{ path, flag string }{
		{options.Tools.Aria2c, "--aria2c"},
		{options.Tools.YTDLP, "--yt-dlp"},
	}
	for _, tool := range required {
		if _, err := exec.LookPath(tool.path); err != nil {
			logger.Warn("downloads disabled: "+tool.path+" cannot run; install it or pass its path with "+tool.flag, "err", err)
			return false
		}
	}
	return true
}

type downloads struct {
	login        *login.Service
	jobs         *jobs.Manager
	previewer    *coursePreviewer
	savedCourses *savedcourse.Service
}

func newDownloads(ctx context.Context, config DownloadOptions, dataDir string, database *sql.DB, box *sealedbox.Box, onDownloaded, onChapterDownloaded func(context.Context) error, startGate sync.Locker, logger *slog.Logger) (downloads, error) {
	if !config.canFindTools(logger) {
		return downloads{}, nil
	}
	downloader := jobDownloader{
		outputDir:       config.OutputDir,
		logDir:          filepath.Join(dataDir, jobLogsDirName),
		captionLanguage: config.CaptionLanguage,
		tools:           config.Tools,
	}
	loginService := newLoginService(config.ChromeDataDir, database, box, logger)
	manager := jobs.NewManager(jobs.Deps{
		Downloader:    downloader,
		Tokens:        loginService,
		Store:         sqlite.NewJobStore(database),
		Logger:        logger,
		Now:           time.Now,
		ClassifyError: classifyDownloadError,
		StartGate:     startGate,
		OnChapterDone: func(ctx context.Context, job jobs.Job) {
			if err := onChapterDownloaded(ctx); err != nil {
				logger.Error("refresh the library after a chapter", "job", job.ID, "err", err)
			}
		},
		OnFinished: func(ctx context.Context, job jobs.Job) {
			if job.Status != jobs.StatusSucceeded && job.Progress.FinishedCount == 0 {
				return
			}
			if err := onDownloaded(ctx); err != nil {
				logger.Error("refresh the library after a download", "job", job.ID, "err", err)
			}
		},
	})
	if err := manager.Restore(ctx); err != nil {
		return downloads{}, fmt.Errorf("restore download jobs: %w", err)
	}
	logger.Info("downloads enabled", "output", config.OutputDir)
	previewer := &coursePreviewer{login: loginService, outputDir: config.OutputDir, captionLanguage: config.CaptionLanguage, logger: logger}
	saved := savedcourse.NewService(sqlite.NewSavedCourseStore(database), time.Now)
	return downloads{login: loginService, jobs: manager, previewer: previewer, savedCourses: saved}, nil
}

func (configured downloads) workers() []func(context.Context) error {
	if configured.jobs == nil {
		return nil
	}
	return []func(context.Context) error{configured.jobs.Run}
}

// coursePreviewer is a nil interface, not a nil pointer inside one, when downloads are off.
func (configured downloads) coursePreviewer() httpapi.CoursePreviewer {
	if configured.previewer == nil {
		return nil
	}
	return configured.previewer
}
