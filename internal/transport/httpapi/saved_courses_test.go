package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/download"
	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/savedcourse"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

const savedCourseURL = "https://acme.udemy.com/course/go/"

type memorySavedCourses struct{ courses []savedcourse.Course }

func (store *memorySavedCourses) Create(_ context.Context, courseURL string, createdAt time.Time) (savedcourse.Course, error) {
	for _, existing := range store.courses {
		if existing.CourseURL == courseURL {
			return savedcourse.Course{}, savedcourse.ErrDuplicate
		}
	}
	course := savedcourse.Course{ID: int64(len(store.courses) + 1), CourseURL: courseURL, CreatedAt: createdAt}
	store.courses = append(store.courses, course)
	return course, nil
}

func (store *memorySavedCourses) UpdateURL(_ context.Context, id int64, courseURL string) (savedcourse.Course, error) {
	for position := range store.courses {
		if store.courses[position].ID == id {
			store.courses[position].CourseURL, store.courses[position].Title = courseURL, ""
			return store.courses[position], nil
		}
	}
	return savedcourse.Course{}, savedcourse.ErrNotFound
}

func (store *memorySavedCourses) UpdateTitle(_ context.Context, id int64, title string) error {
	for position := range store.courses {
		if store.courses[position].ID == id {
			store.courses[position].Title = title
			return nil
		}
	}
	return savedcourse.ErrNotFound
}

func (store *memorySavedCourses) Get(_ context.Context, id int64) (savedcourse.Course, error) {
	for _, course := range store.courses {
		if course.ID == id {
			return course, nil
		}
	}
	return savedcourse.Course{}, savedcourse.ErrNotFound
}

func (store *memorySavedCourses) Delete(_ context.Context, id int64) error {
	for position, course := range store.courses {
		if course.ID == id {
			store.courses = append(store.courses[:position], store.courses[position+1:]...)
			return nil
		}
	}
	return savedcourse.ErrNotFound
}

func (store *memorySavedCourses) List(context.Context) ([]savedcourse.Course, error) {
	return store.courses, nil
}

type fakePreviewer struct {
	preview download.Preview
	err     error
}

func (previewer fakePreviewer) Preview(context.Context, string) (download.Preview, error) {
	return previewer.preview, previewer.err
}

func newSavedCoursesApp(t *testing.T, previewer fakePreviewer) testApp {
	t.Helper()
	service := savedcourse.NewService(&memorySavedCourses{}, time.Now)
	return newTestAppWithDeps(t, libraryFixture, func(deps *Deps) {
		deps.SavedCourses, deps.Previewer = service, previewer
	})
}

func TestASavedCourseKeepsTheTitleItWasPreviewedWith(t *testing.T) {
	preview := download.Preview{CourseTitle: "Go", Chapters: []download.ChapterPreview{{Index: 1, Dir: "01 - Intro", Lectures: []download.LecturePreview{
		{Number: 1, Title: "Welcome", Kind: udemy.KindVideo, DurationSeconds: 90, IsPresent: true, IsDownloadable: true},
	}}}}
	app := newSavedCoursesApp(t, fakePreviewer{preview: preview})
	saved := decode[gen.SavedCourse](t, app.do(t, http.MethodPost, "/api/saved-courses", gen.SavedCourseDraft{CourseUrl: savedCourseURL + "learn/"}))

	got := decode[gen.CoursePreview](t, app.do(t, http.MethodPost, "/api/saved-courses/1/preview", nil))
	if got.Title != "Go" || len(got.Chapters) != 1 || !got.Chapters[0].Lectures[0].IsPresent {
		t.Errorf("preview = %+v; want the planned course with its lecture marked present", got)
	}
	listed := decode[[]gen.SavedCourse](t, app.do(t, http.MethodGet, "/api/saved-courses", nil))
	if len(listed) != 1 || listed[0].Id != saved.Id || listed[0].Title == nil || *listed[0].Title != "Go" || listed[0].CourseUrl != savedCourseURL {
		t.Errorf("listed = %+v; want one normalized link titled Go", listed)
	}
}

func TestSavingTheSameCourseTwiceIsAConflict(t *testing.T) {
	app := newSavedCoursesApp(t, fakePreviewer{})
	app.do(t, http.MethodPost, "/api/saved-courses", gen.SavedCourseDraft{CourseUrl: savedCourseURL})
	assertProblem(t, app.do(t, http.MethodPost, "/api/saved-courses", gen.SavedCourseDraft{CourseUrl: savedCourseURL}), http.StatusConflict)
	assertProblem(t, app.do(t, http.MethodPost, "/api/saved-courses", gen.SavedCourseDraft{CourseUrl: "https://example.com/course/go/"}), http.StatusBadRequest)
}

func TestAFailedPreviewTellsTheLearnerWhatToFix(t *testing.T) {
	cases := map[string]struct {
		kind jobs.ErrorKind
		want int
	}{
		"login to fix":          {jobs.ErrorKindLogin, http.StatusBadRequest},
		"course not enrolled":   {jobs.ErrorKindCourseNotFound, http.StatusNotFound},
		"udemy cannot be asked": {jobs.ErrorKindOther, http.StatusBadGateway},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			app := newSavedCoursesApp(t, fakePreviewer{err: &download.PreviewError{Kind: testCase.kind, Err: errors.New("udemy said no")}})
			app.do(t, http.MethodPost, "/api/saved-courses", gen.SavedCourseDraft{CourseUrl: savedCourseURL})
			assertProblem(t, app.do(t, http.MethodPost, "/api/saved-courses/1/preview", nil), testCase.want)
		})
	}
}

func TestSavedCoursesExplainWhenDownloadsAreOff(t *testing.T) {
	app := newTestApp(t)
	assertProblem(t, app.do(t, http.MethodGet, "/api/saved-courses", nil), http.StatusServiceUnavailable)
}

func TestJobDetailIsAskedForOnlyByAKnownJob(t *testing.T) {
	assertProblem(t, newDownloadsApp(t).do(t, http.MethodGet, "/api/jobs/missing/detail", nil), http.StatusNotFound)
	assertProblem(t, newTestApp(t).do(t, http.MethodGet, "/api/jobs/any/detail", nil), http.StatusServiceUnavailable)
}
