package archive

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/vukiman1/udemy-studio/internal/library"
)

var ErrIncompleteOnDrive = errors.New("the chapter is not complete on Drive")

type DownloadChapter struct {
	Dir          string
	Files        int
	SizeBytes    int64
	PendingBytes int64
	MissingFiles int
}

func Downloadable(catalog Catalog, stored []StoredFile, staged map[string]int64, isHere func(chapter string) bool) []DownloadChapter {
	onDrive := catalog.locate(stored)
	var offered []DownloadChapter
	for _, dir := range catalog.Chapters() {
		if isHere(dir) {
			continue
		}
		chapter := DownloadChapter{Dir: dir}
		for _, file := range chapterFiles(catalog, dir) {
			chapter.Files++
			chapter.SizeBytes += file.SizeBytes
			chapter.PendingBytes += max(0, file.SizeBytes-staged[file.Path])
			if !file.isIntactIn(onDrive) {
				chapter.MissingFiles++
			}
		}
		offered = append(offered, chapter)
	}
	return offered
}

func SelectDownloads(offered []DownloadChapter, chapters []string) (pendingBytes int64, err error) {
	if len(chapters) == 0 {
		return 0, ErrNoChapters
	}
	for _, wanted := range chapters {
		position := slices.IndexFunc(offered, func(chapter DownloadChapter) bool { return chapter.Dir == wanted })
		if position < 0 {
			return 0, fmt.Errorf("%w: %q", ErrUnknownChapter, wanted)
		}
		if offered[position].MissingFiles > 0 {
			return 0, fmt.Errorf("%w: %q", ErrIncompleteOnDrive, wanted)
		}
		pendingBytes += offered[position].PendingBytes
	}
	return pendingBytes, nil
}

func (file CatalogFile) isIntactIn(onDrive map[string]StoredFile) bool {
	found, isStored := onDrive[PathKey(file.Path)]
	return isStored && found.SizeBytes == file.SizeBytes && found.MD5 == file.MD5
}

func (catalog Catalog) checkCourse(courseID string) error {
	dir := catalog.Course.Dir
	if !fs.ValidPath(dir) || strings.Contains(dir, "/") || strings.HasPrefix(dir, ".") || library.CourseID(dir) != courseID {
		return fmt.Errorf("%w: invalid course folder %q", ErrUnreadableCatalog, dir)
	}
	return nil
}
