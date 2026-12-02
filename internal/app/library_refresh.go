package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
	"github.com/vukiman1/udemy-studio/internal/search"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

// libraryRefresher keeps what is derived from the library, lecture keys and the subtitle index, in step with it.
type libraryRefresher struct {
	catalog  *library.Catalog
	media    fs.FS
	progress *progress.Service
	notes    *notes.Service
	search   *search.Service
	// compression is nil when ffmpeg or ffprobe is missing.
	compression *transcode.Service
	logger      *slog.Logger
}

// afterLibraryChanged runs whenever files were added, by a download or a translation: a rescan switches lectures
// whose manifest appeared to their Udemy id keys, so progress and notes must follow before anyone reads them.
func (refresher libraryRefresher) afterLibraryChanged(ctx context.Context) error {
	if err := refresher.catalog.Rescan(); err != nil {
		return fmt.Errorf("rescan library: %w", err)
	}
	if refresher.compression != nil {
		refresher.compression.Resurvey()
	}
	return errors.Join(
		adoptLectureKeys(ctx, refresher.catalog, refresher.progress, refresher.notes),
		refresher.search.Rebuild(ctx, refresher.catalog, refresher.media),
	)
}

// afterChapterDownloaded makes a finished chapter playable while its course goes on downloading: only the catalog
// and the keys follow, since rebuilding the subtitle index for every chapter would cost more than it offers.
func (refresher libraryRefresher) afterChapterDownloaded(ctx context.Context) error {
	if err := refresher.catalog.Rescan(); err != nil {
		return fmt.Errorf("rescan library: %w", err)
	}
	return adoptLectureKeys(ctx, refresher.catalog, refresher.progress, refresher.notes)
}

// adoptLectureKeys moves what was saved under a lecture's path key once a manifest gives it its Udemy id.
func adoptLectureKeys(ctx context.Context, catalog *library.Catalog, progressService *progress.Service, notesService *notes.Service) error {
	renames := catalog.Current().KeyRenames()
	return errors.Join(progressService.AdoptKeys(ctx, renames), notesService.AdoptKeys(ctx, renames))
}

// indexSubtitles runs in the background at start, so the player answers while the index is built.
func (refresher libraryRefresher) indexSubtitles(ctx context.Context) error {
	started := time.Now()
	// A failed rebuild leaves the last index in place, so it must not stop the server.
	switch err := refresher.search.Rebuild(ctx, refresher.catalog, refresher.media); {
	case err == nil:
		refresher.logger.Info("subtitles indexed", "took", time.Since(started).Round(time.Millisecond))
	case ctx.Err() == nil:
		refresher.logger.Error("subtitle index not refreshed; search answers from the last one", "err", err)
	}
	return nil
}
