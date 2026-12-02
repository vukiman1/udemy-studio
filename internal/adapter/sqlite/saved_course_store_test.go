package sqlite

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/savedcourse"
)

func openTestSavedCourses(t *testing.T) *savedcourse.Service {
	t.Helper()
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return savedcourse.NewService(NewSavedCourseStore(database), func() time.Time { return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC) })
}

func TestTheSameCourseLinkIsSavedOnlyOnce(t *testing.T) {
	service := openTestSavedCourses(t)
	if _, err := service.Add(t.Context(), "https://acme.udemy.com/course/go/learn/lecture/42"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := service.Add(t.Context(), "https://acme.udemy.com/course/go/"); !errors.Is(err, savedcourse.ErrDuplicate) {
		t.Errorf("Add of the same course = %v; want ErrDuplicate", err)
	}
}

func TestChangingTheLinkForgetsTheOldTitle(t *testing.T) {
	service := openTestSavedCourses(t)
	saved, err := service.Add(t.Context(), "https://acme.udemy.com/course/go/")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := service.RememberTitle(t.Context(), saved.ID, "Go"); err != nil {
		t.Fatalf("RememberTitle: %v", err)
	}
	changed, err := service.ChangeURL(t.Context(), saved.ID, "https://acme.udemy.com/course/rust/")
	if err != nil || changed.Title != "" || changed.CourseURL != "https://acme.udemy.com/course/rust/" {
		t.Errorf("ChangeURL = %+v, %v; want the new link with no title", changed, err)
	}
}

func TestOnlyUdemyCourseLinksAreSaved(t *testing.T) {
	service := openTestSavedCourses(t)
	if _, err := service.Add(t.Context(), "https://example.com/course/go/"); err == nil {
		t.Error("Add of a non-Udemy link succeeded; want an error")
	}
}

func TestDeletingAMissingSavedCourseSaysSo(t *testing.T) {
	service := openTestSavedCourses(t)
	if err := service.Delete(t.Context(), 99); !errors.Is(err, savedcourse.ErrNotFound) {
		t.Errorf("Delete = %v; want ErrNotFound", err)
	}
}
