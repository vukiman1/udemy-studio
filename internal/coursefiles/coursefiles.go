package coursefiles

import (
	"fmt"
	"io/fs"
	"mime"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
)

const fallbackContentType = "application/octet-stream"

var (
	downloadSuffixes   = []string{".aria2", ".part", ".ytdl"}
	unfinishedSuffixes = append([]string{".partial", ".tmp"}, downloadSuffixes...)
	contentTypes       = map[string]string{
		".mp4":  "video/mp4",
		".vtt":  "text/vtt; charset=utf-8",
		".srt":  "application/x-subrip",
		".html": "text/html; charset=utf-8",
		".json": "application/json",
		".jpg":  "image/jpeg",
		".pdf":  "application/pdf",
	}
)

type File struct {
	Path       string
	SizeBytes  int64
	ModifiedAt time.Time
}

func List(files fs.FS, courseDir string) ([]File, error) {
	return list(files, courseDir, isFinished)
}

func UnfinishedDownloads(files fs.FS, courseDir string) ([]File, error) {
	return list(files, courseDir, func(name string) bool { return hasAnySuffix(name, downloadSuffixes) })
}

func list(files fs.FS, courseDir string, isWanted func(name string) bool) ([]File, error) {
	var listed []File
	err := fs.WalkDir(files, courseDir, func(walked string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return skipHiddenDir(walked, courseDir, entry.Name())
		}
		if !isWanted(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		listed = append(listed, File{Path: strings.TrimPrefix(walked, courseDir+"/"), SizeBytes: info.Size(), ModifiedAt: info.ModTime()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list course %s: %w", courseDir, err)
	}
	return listed, nil
}

func skipHiddenDir(walked, courseDir, name string) error {
	if walked != courseDir && strings.HasPrefix(name, ".") {
		return fs.SkipDir
	}
	return nil
}

func ChapterOf(filePath string) string {
	chapter, _, isInFolder := strings.Cut(filePath, "/")
	if !isInFolder {
		return ""
	}
	return chapter
}

func isFinished(name string) bool {
	if name == library.ManifestFile {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return false
	}
	return !hasAnySuffix(name, unfinishedSuffixes)
}

func hasAnySuffix(name string, suffixes []string) bool {
	return slices.ContainsFunc(suffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}

func ContentType(name string) string {
	extension := strings.ToLower(path.Ext(name))
	if known, found := contentTypes[extension]; found {
		return known
	}
	if guessed := mime.TypeByExtension(extension); guessed != "" {
		return guessed
	}
	return fallbackContentType
}
