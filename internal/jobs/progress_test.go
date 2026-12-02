package jobs

import "testing"

func TestLecturesAlreadyOnDiskDoNotCountAsFetchedVideo(t *testing.T) {
	job := Job{}
	job.apply(Event{Kind: EventLectureDone, WasComplete: true})
	job.apply(Event{Kind: EventLectureDone, FetchSeconds: 120})
	if job.Progress.DoneSeconds != 120 || job.Progress.FinishedCount != 2 {
		t.Errorf("progress = %+v; want 120s done over 2 finished lectures", job.Progress)
	}
}

func TestDetailFollowsEachLectureFromPendingToItsOutcome(t *testing.T) {
	detail := newDetail([]PlannedChapter{{Index: 1, Dir: "01 - Intro", Lectures: []PlannedLecture{
		{Number: 1, Title: "Have", IsComplete: true},
		{Number: 2, Title: "Fetch"},
		{Number: 3, Title: "Break"},
		{Number: 4, Title: "Wait"},
	}}})
	at := func(kind EventKind, number int) Event {
		return Event{Kind: kind, ChapterIndex: 1, LectureNumber: number, WasComplete: number == 1}
	}
	detail.apply(at(EventLectureStarted, 1))
	detail.apply(at(EventLectureDone, 1))
	detail.apply(at(EventLectureStarted, 2))
	if state := detail.Chapters[0].Lectures[1].State; state != LectureActive {
		t.Errorf("lecture being fetched is %s; want active", state)
	}
	detail.apply(at(EventLectureDone, 2))
	detail.apply(at(EventLectureFailed, 3))

	var got []LectureState
	for _, lecture := range detail.Chapters[0].Lectures {
		got = append(got, lecture.State)
	}
	want := []LectureState{LectureSkipped, LectureDone, LectureFailed, LecturePending}
	for position := range want {
		if got[position] != want[position] {
			t.Fatalf("states = %v; want %v", got, want)
		}
	}
}

func TestAFailedLectureKeepsItsReasonInTheDetail(t *testing.T) {
	detail := newDetail([]PlannedChapter{{Index: 1, Lectures: []PlannedLecture{{Number: 1, Title: "Locked"}}}})
	detail.apply(Event{Kind: EventLectureFailed, ChapterIndex: 1, LectureNumber: 1, Reason: "DRM-protected", IsRetryable: false})
	lecture := detail.Chapters[0].Lectures[0]
	if lecture.State != LectureFailed || lecture.Reason != "DRM-protected" || lecture.IsRetryable {
		t.Errorf("lecture = %+v; want failed with its reason and no retry", lecture)
	}
}
