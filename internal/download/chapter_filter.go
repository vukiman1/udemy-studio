package download

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

var ErrInvalidChapterFilter = errors.New("invalid chapter filter")

// ChapterFilter holds the chapter ranges to download; nil downloads every chapter.
type ChapterFilter []chapterRange

type chapterRange struct {
	first, last int
}

// ParseChapterFilter reads a list like "1,3-5,7"; an empty one selects every chapter.
func ParseChapterFilter(text string) (ChapterFilter, error) {
	if text == "" {
		return nil, nil
	}
	var filter ChapterFilter
	for part := range strings.SplitSeq(text, ",") {
		chapters, err := parseChapterRange(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		filter = append(filter, chapters)
	}
	return filter, nil
}

func parseChapterRange(part string) (chapterRange, error) {
	first, last, isRange := strings.Cut(part, "-")
	if !isRange {
		last = first
	}
	start, startErr := strconv.Atoi(strings.TrimSpace(first))
	end, endErr := strconv.Atoi(strings.TrimSpace(last))
	if startErr != nil || endErr != nil || start > end {
		return chapterRange{}, fmt.Errorf("%w: %q, expected e.g. 1,3-5,7", ErrInvalidChapterFilter, part)
	}
	return chapterRange{first: start, last: end}, nil
}

func (filter ChapterFilter) includes(index int) bool {
	return filter == nil || slices.ContainsFunc(filter, func(chapters chapterRange) bool {
		return index >= chapters.first && index <= chapters.last
	})
}

func (filter ChapterFilter) lectureCount(plan udemy.Plan) int {
	count := 0
	for _, chapter := range plan.Chapters {
		if !filter.includes(chapter.Index) {
			continue
		}
		for _, lecture := range chapter.Lectures {
			if isSupported(lecture) {
				count++
			}
		}
	}
	return count
}

// schedule lists the lectures a download visits and the video length it still has to fetch.
func (filter ChapterFilter) schedule(courseDir string, plan udemy.Plan) ([]jobs.PlannedChapter, int) {
	planned := []jobs.PlannedChapter{}
	pendingSeconds := 0
	for _, chapter := range plan.Chapters {
		if !filter.includes(chapter.Index) {
			continue
		}
		scheduled := jobs.PlannedChapter{Index: chapter.Index, Dir: chapter.Dir}
		for _, lecture := range chapter.Lectures {
			if !isSupported(lecture) {
				continue
			}
			chapterDir := filepath.Join(courseDir, chapter.Dir)
			isComplete := isLectureComplete(chapterDir, lecture)
			pendingSeconds += videoSecondsToFetch(chapterDir, lecture)
			scheduled.Lectures = append(scheduled.Lectures, jobs.PlannedLecture{ID: lecture.ID, Number: lecture.Number, Title: lecture.Title, Seconds: lecture.DurationSeconds, IsComplete: isComplete})
		}
		planned = append(planned, scheduled)
	}
	return planned, pendingSeconds
}

// videoSecondsToFetch is zero once the video is on disk, so a lecture missing only a caption does not skew the estimate.
func videoSecondsToFetch(chapterDir string, lecture udemy.LecturePlan) int {
	if isDownloaded(filepath.Join(chapterDir, lecture.File)) {
		return 0
	}
	return lecture.DurationSeconds
}
