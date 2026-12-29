package publish

import (
	"errors"
	"fmt"
	"slices"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

var (
	ErrNoChapters     = errors.New("choose at least one chapter to publish")
	ErrUnknownChapter = errors.New("no such chapter in the course")
)

type ChapterPlan struct {
	Dir          string
	Files        int
	SizeBytes    int64
	PendingBytes int64
	IsPublished  bool
	HasChanges   bool
}

type Selection struct {
	Files        []coursefiles.File
	TotalBytes   int64
	PendingBytes int64
	Chapters     []string
}

func (plan Plan) Chapters() []ChapterPlan {
	var chapters []ChapterPlan
	for _, file := range plan.Files {
		dir := coursefiles.ChapterOf(file.Path)
		if dir == "" {
			continue
		}
		if len(chapters) == 0 || chapters[len(chapters)-1].Dir != dir {
			chapters = append(chapters, ChapterPlan{Dir: dir, IsPublished: plan.isChapterPublished(dir), HasChanges: plan.hasChanges(dir)})
		}
		chapters[len(chapters)-1].Files++
		chapters[len(chapters)-1].SizeBytes += file.SizeBytes
		chapters[len(chapters)-1].PendingBytes += plan.pendingBytes(file)
	}
	return chapters
}

func (plan Plan) SharedBytes() int64 {
	var shared int64
	for _, file := range plan.Files {
		if coursefiles.ChapterOf(file.Path) == "" {
			shared += file.SizeBytes
		}
	}
	return shared
}

func (plan Plan) Select(chapters []string) (Selection, error) {
	if len(chapters) == 0 {
		return Selection{}, ErrNoChapters
	}
	known := plan.Chapters()
	for _, chapter := range chapters {
		if !slices.ContainsFunc(known, func(candidate ChapterPlan) bool { return candidate.Dir == chapter }) {
			return Selection{}, fmt.Errorf("%w: %q", ErrUnknownChapter, chapter)
		}
	}
	selection := Selection{}
	for _, candidate := range known {
		if slices.Contains(chapters, candidate.Dir) {
			selection.Chapters = append(selection.Chapters, candidate.Dir)
		}
	}
	for _, file := range plan.Files {
		chapter := coursefiles.ChapterOf(file.Path)
		if chapter == "" || slices.Contains(chapters, chapter) {
			selection.Files = append(selection.Files, file)
			selection.TotalBytes += file.SizeBytes
			selection.PendingBytes += plan.pendingBytes(file)
		}
	}
	return selection, nil
}

func (plan Plan) isChapterPublished(dir string) bool {
	if plan.Published == nil || plan.Published.Course.Dir != plan.Course.Dir {
		return false
	}
	return len(plan.Published.Chapters) == 0 || slices.Contains(plan.Published.Chapters, dir)
}

func (plan Plan) pendingBytes(file coursefiles.File) int64 {
	object, found := plan.Remote[ObjectKey(plan.Course.Dir, file.Path)]
	if found && isUpToDate(object, file) {
		return 0
	}
	return file.SizeBytes
}
