package jobs

import (
	"errors"
	"slices"
)

var ErrNoDetail = errors.New("no lecture detail for this job; it was kept only while the app ran")

type LectureState string

const (
	LecturePending LectureState = "pending"
	LectureActive  LectureState = "active"
	LectureDone    LectureState = "done"
	LectureSkipped LectureState = "skipped"
	LectureFailed  LectureState = "failed"
)

type DetailLecture struct {
	ID          int64
	Number      int
	Title       string
	Seconds     int
	State       LectureState
	Reason      string
	IsRetryable bool
}

type DetailChapter struct {
	Index    int
	Dir      string
	Lectures []DetailLecture
}

// Detail is where each lecture of a job stands; it is kept in memory, since only the summary needs to survive a restart.
type Detail struct {
	Chapters []DetailChapter
}

func newDetail(plan []PlannedChapter) *Detail {
	detail := &Detail{Chapters: make([]DetailChapter, len(plan))}
	for position, chapter := range plan {
		lectures := make([]DetailLecture, len(chapter.Lectures))
		for lecturePosition, lecture := range chapter.Lectures {
			state := LecturePending
			if lecture.IsComplete {
				state = LectureSkipped
			}
			lectures[lecturePosition] = DetailLecture{ID: lecture.ID, Number: lecture.Number, Title: lecture.Title, Seconds: lecture.Seconds, State: state}
		}
		detail.Chapters[position] = DetailChapter{Index: chapter.Index, Dir: chapter.Dir, Lectures: lectures}
	}
	return detail
}

func (detail *Detail) apply(event Event) {
	switch event.Kind {
	case EventLectureStarted:
		detail.set(event, LectureActive)
	case EventLectureDone:
		detail.set(event, LectureDone)
	case EventLectureFailed:
		detail.set(event, LectureFailed)
	case EventCourseStarted, EventChapterDone, EventSummary:
	}
}

// A lecture found complete stays skipped; only an outcome that is a failure replaces that.
func (detail *Detail) set(event Event, state LectureState) {
	if event.WasComplete && state != LectureFailed {
		return
	}
	for chapterPosition := range detail.Chapters {
		chapter := &detail.Chapters[chapterPosition]
		if chapter.Index != event.ChapterIndex {
			continue
		}
		for lecturePosition := range chapter.Lectures {
			if chapter.Lectures[lecturePosition].Number == event.LectureNumber {
				chapter.Lectures[lecturePosition].State = state
				if state == LectureFailed {
					chapter.Lectures[lecturePosition].Reason, chapter.Lectures[lecturePosition].IsRetryable = event.Reason, event.IsRetryable
				}
				return
			}
		}
	}
}

func (detail *Detail) clone() Detail {
	chapters := slices.Clone(detail.Chapters)
	for position := range chapters {
		chapters[position].Lectures = slices.Clone(chapters[position].Lectures)
	}
	return Detail{Chapters: chapters}
}
