package transcode

import (
	"context"
	"slices"
	"sync"
	"testing"
)

type fakeQueue struct {
	mutex   sync.Mutex
	courses []QueuedCourse
}

func (queue *fakeQueue) Save(_ context.Context, queued QueuedCourse) error {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	index := slices.IndexFunc(queue.courses, func(course QueuedCourse) bool { return course.CourseID == queued.CourseID })
	if index >= 0 {
		queue.courses[index] = queued
		return nil
	}
	queue.courses = append(queue.courses, queued)
	return nil
}

func (queue *fakeQueue) Remove(_ context.Context, courseID string) error {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	queue.courses = slices.DeleteFunc(queue.courses, func(course QueuedCourse) bool { return course.CourseID == courseID })
	return nil
}

func (queue *fakeQueue) List(context.Context) ([]QueuedCourse, error) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	return slices.Clone(queue.courses), nil
}

func (queue *fakeQueue) length() int {
	courses, _ := queue.List(context.Background())
	return len(courses)
}

func TestARestartCarriesOnWithWhatWasUnfinished(t *testing.T) {
	videos, leases, queue := newFakeVideos(), newFakeLeases(), &fakeQueue{}
	videos.blockOn = drifts
	first, courseID, stop := runService(t, videos, leases, queue)
	if _, err := first.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForFinished(t, first, courseID, 1)
	stop()
	if files := videos.snapshot(); files[shrinks].Codec != HEVCCodec || queue.length() != 1 {
		t.Fatalf("after the shutdown: %s = %+v, %d queued; want it compressed and the course remembered", shrinks, files[shrinks], queue.length())
	}

	close(videos.unblock)
	second, _, _ := runService(t, videos, leases, queue)
	run := waitFor(t, second, courseID, StateDone)
	if run.Total != 2 || run.Finished != 2 {
		t.Errorf("resumed run = %+v; want only the two videos left", run)
	}
	if queue.length() != 0 {
		t.Errorf("%d courses still remembered after the run finished", queue.length())
	}
}

func TestACancelledCompressionStaysCancelledAfterARestart(t *testing.T) {
	videos, leases, queue := newFakeVideos(), newFakeLeases(), &fakeQueue{}
	videos.blockOn = shrinks
	service, courseID, stop := runService(t, videos, leases, queue)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, service, courseID, StateRunning)
	if err := service.Cancel(t.Context(), courseID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	waitFor(t, service, courseID, StateCancelled)
	stop()
	if queue.length() != 0 {
		t.Errorf("%d courses remembered after a cancel; want none", queue.length())
	}
}

func TestACourseThatIsGoneIsDroppedFromTheQueue(t *testing.T) {
	queue := &fakeQueue{courses: []QueuedCourse{{CourseID: "gone", Chapters: []string{introChapter}}}}
	service, courseID, _ := runService(t, newFakeVideos(), newFakeLeases(), queue)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, service, courseID, StateDone)
	if queue.length() != 0 {
		t.Errorf("%d courses remembered; want the missing one dropped", queue.length())
	}
}
