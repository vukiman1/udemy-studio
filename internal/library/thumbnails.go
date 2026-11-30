package library

import (
	"io/fs"
	"path"
	"strconv"
)

const (
	// ThumbnailsDir sits inside a chapter folder, so a chapter is published together with its previews.
	ThumbnailsDir      = "thumbnails"
	thumbnailVTTSuffix = ".vtt"
	spriteSuffix       = ".jpg"
)

type ThumbnailFiles struct {
	VTTPath    string
	SpritePath string
}

// ThumbnailNames are keyed by the Udemy id, so renumbering a lecture keeps its previews.
func ThumbnailNames(udemyID int64) (vtt, sprite string) {
	stem := strconv.FormatInt(udemyID, 10)
	return stem + thumbnailVTTSuffix, stem + spriteSuffix
}

func thumbnailsOf(downloads fs.FS, chapterDir string, udemyID int64) *ThumbnailFiles {
	vtt, sprite := ThumbnailNames(udemyID)
	files := ThumbnailFiles{VTTPath: path.Join(chapterDir, ThumbnailsDir, vtt), SpritePath: path.Join(chapterDir, ThumbnailsDir, sprite)}
	if udemyID == 0 || !isFile(downloads, files.VTTPath) || !isFile(downloads, files.SpritePath) {
		return nil
	}
	return &files
}
