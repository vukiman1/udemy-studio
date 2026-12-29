package archive

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

var (
	ErrNoChapters     = errors.New("choose at least one chapter")
	ErrUnknownChapter = errors.New("no such chapter in the course")
)

type Checksum struct {
	SizeBytes  int64
	ModifiedAt time.Time
	MD5        string
}

func (checksum Checksum) isOf(file coursefiles.File) bool {
	return checksum.MD5 != "" && checksum.SizeBytes == file.SizeBytes && checksum.ModifiedAt.Equal(file.ModifiedAt)
}

type Plan struct {
	Chapters      []ChapterPlan
	SharedBytes   int64
	SharedPending int64
	FreeBytes     *int64

	Downloads      []DownloadChapter
	LocalFreeBytes int64
}

type ChapterPlan struct {
	Dir          string
	Files        int
	SizeBytes    int64
	PendingBytes int64
	IsArchived   bool
	HasChanges   bool
}

func Compare(local []coursefiles.File, checksums map[string]Checksum, catalog Catalog, stored []StoredFile) Plan {
	onDrive := catalog.locate(stored)
	archivedChapters := catalog.Verified(stored).Chapters()
	var plan Plan
	positions := map[string]int{}
	for _, file := range local {
		isPending := !isStored(file, checksums[file.Path], onDrive)
		dir := coursefiles.ChapterOf(file.Path)
		if dir == "" {
			plan.SharedBytes += file.SizeBytes
			plan.SharedPending += pendingBytes(file, isPending)
			continue
		}
		position, isKnown := positions[dir]
		if !isKnown {
			position = len(plan.Chapters)
			positions[dir] = position
			plan.Chapters = append(plan.Chapters, ChapterPlan{Dir: dir, IsArchived: slices.Contains(archivedChapters, dir)})
		}
		chapter := &plan.Chapters[position]
		chapter.Files++
		chapter.SizeBytes += file.SizeBytes
		chapter.PendingBytes += pendingBytes(file, isPending)
		chapter.HasChanges = chapter.HasChanges || (chapter.IsArchived && isPending)
	}
	return plan
}

func (plan Plan) Select(chapters []string) (pendingBytes int64, err error) {
	if len(chapters) == 0 {
		return 0, ErrNoChapters
	}
	pendingBytes = plan.SharedPending
	for _, wanted := range chapters {
		position := slices.IndexFunc(plan.Chapters, func(chapter ChapterPlan) bool { return chapter.Dir == wanted })
		if position < 0 {
			return 0, fmt.Errorf("%w: %q", ErrUnknownChapter, wanted)
		}
		pendingBytes += plan.Chapters[position].PendingBytes
	}
	return pendingBytes, nil
}

func isStored(file coursefiles.File, checksum Checksum, onDrive map[string]StoredFile) bool {
	stored, found := onDrive[PathKey(file.Path)]
	return found && checksum.isOf(file) && stored.MD5 == checksum.MD5
}

func pendingBytes(file coursefiles.File, isPending bool) int64 {
	if !isPending {
		return 0
	}
	return file.SizeBytes
}
