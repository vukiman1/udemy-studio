package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/savedcourse"
)

const uniqueConstraintFailure = "UNIQUE constraint failed"

type SavedCourseStore struct {
	queries *gen.Queries
}

func NewSavedCourseStore(database *sql.DB) *SavedCourseStore {
	return &SavedCourseStore{queries: gen.New(database)}
}

func (store *SavedCourseStore) Create(ctx context.Context, courseURL string, createdAt time.Time) (savedcourse.Course, error) {
	row, err := store.queries.CreateSavedCourse(ctx, gen.CreateSavedCourseParams{CourseUrl: courseURL, CreatedAt: formatTime(createdAt)})
	if err != nil {
		return savedcourse.Course{}, savedCourseError("insert", courseURL, err)
	}
	return toSavedCourse(row)
}

func (store *SavedCourseStore) UpdateURL(ctx context.Context, id int64, courseURL string) (savedcourse.Course, error) {
	row, err := store.queries.UpdateSavedCourseURL(ctx, gen.UpdateSavedCourseURLParams{CourseUrl: courseURL, ID: id})
	if err != nil {
		return savedcourse.Course{}, savedCourseError("update", courseURL, err)
	}
	return toSavedCourse(row)
}

func (store *SavedCourseStore) UpdateTitle(ctx context.Context, id int64, title string) error {
	changed, err := store.queries.UpdateSavedCourseTitle(ctx, gen.UpdateSavedCourseTitleParams{Title: title, ID: id})
	if err != nil {
		return fmt.Errorf("update title of saved course %d: %w", id, err)
	}
	if changed == 0 {
		return savedcourse.ErrNotFound
	}
	return nil
}

func (store *SavedCourseStore) Get(ctx context.Context, id int64) (savedcourse.Course, error) {
	row, err := store.queries.GetSavedCourse(ctx, id)
	if err != nil {
		return savedcourse.Course{}, savedCourseError("read", fmt.Sprint(id), err)
	}
	return toSavedCourse(row)
}

func (store *SavedCourseStore) Delete(ctx context.Context, id int64) error {
	deleted, err := store.queries.DeleteSavedCourse(ctx, id)
	if err != nil {
		return fmt.Errorf("delete saved course %d: %w", id, err)
	}
	if deleted == 0 {
		return savedcourse.ErrNotFound
	}
	return nil
}

func (store *SavedCourseStore) List(ctx context.Context) ([]savedcourse.Course, error) {
	rows, err := store.queries.ListSavedCourses(ctx)
	if err != nil {
		return nil, fmt.Errorf("list saved courses: %w", err)
	}
	courses := make([]savedcourse.Course, len(rows))
	for position, row := range rows {
		if courses[position], err = toSavedCourse(row); err != nil {
			return nil, err
		}
	}
	return courses, nil
}

func savedCourseError(action, subject string, err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return savedcourse.ErrNotFound
	case strings.Contains(err.Error(), uniqueConstraintFailure):
		return savedcourse.ErrDuplicate
	}
	return fmt.Errorf("%s saved course %s: %w", action, subject, err)
}

func toSavedCourse(row gen.SavedCourse) (savedcourse.Course, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return savedcourse.Course{}, fmt.Errorf("saved course %d created_at: %w", row.ID, err)
	}
	return savedcourse.Course{ID: row.ID, CourseURL: row.CourseUrl, Title: row.Title, CreatedAt: createdAt}, nil
}
