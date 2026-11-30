package download

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

var (
	errNoSpriteCues = errors.New("the thumbnail VTT points at no sprite tiles")
	spriteCue       = regexp.MustCompile(`(?m)^[^\r\n]*(#xywh=\d+,\d+,\d+,\d+)`)
)

// thumbnails costs only the seek bar preview when it fails, so a failure is logged rather than recorded against the lecture.
func (run *courseDownload) thumbnails(ctx context.Context, chapterDir string, lecture udemy.LecturePlan) error {
	if lecture.Thumbnails == nil {
		return nil
	}
	err := run.fetchThumbnails(ctx, chapterDir, lecture)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		run.logger.Warn("seek bar preview not downloaded", "lecture", lecture.Title, "err", err)
	}
	return nil
}

// The VTT is written last, so its presence means the sprite it points at is complete.
func (run *courseDownload) fetchThumbnails(ctx context.Context, chapterDir string, lecture udemy.LecturePlan) error {
	dir, err := makeDir(chapterDir, library.ThumbnailsDir)
	if err != nil {
		return err
	}
	vttName, spriteName := library.ThumbnailNames(lecture.ID)
	vttPath, spritePath := filepath.Join(dir, vttName), filepath.Join(dir, spriteName)
	if isDownloaded(vttPath) && isDownloaded(spritePath) {
		return nil
	}
	if err := run.tools.Files.FetchFile(ctx, lecture.Thumbnails.ImageURL, dir, spriteName); err != nil {
		return fmt.Errorf("fetch sprite: %w", err)
	}
	if err := run.tools.Files.FetchFile(ctx, lecture.Thumbnails.VTTURL, run.options.TempDir, vttName); err != nil {
		return fmt.Errorf("fetch thumbnail VTT: %w", err)
	}
	vtt, err := os.ReadFile(filepath.Join(run.options.TempDir, vttName)) //nolint:gosec // reason: the file this download just fetched into its temporary directory
	if err != nil {
		return fmt.Errorf("read thumbnail VTT: %w", err)
	}
	if !spriteCue.Match(vtt) {
		return errNoSpriteCues
	}
	if err := writeLibraryFile(vttPath, spriteCue.ReplaceAll(vtt, []byte(spriteName+"$1"))); err != nil {
		return fmt.Errorf("write thumbnail VTT: %w", err)
	}
	return nil
}
