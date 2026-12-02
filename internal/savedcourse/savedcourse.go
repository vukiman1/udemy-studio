// Package savedcourse keeps the course links a learner wants to download, so one can be planned and downloaded later.
package savedcourse

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vukiman1/udemy-studio/internal/udemy"
)

var (
	ErrNotFound  = errors.New("saved course not found")
	ErrDuplicate = errors.New("this course is already saved")
)

type Course struct {
	ID        int64
	CourseURL string
	// Title is empty until the course has been planned once.
	Title     string
	CreatedAt time.Time
}

type Store interface {
	Create(ctx context.Context, courseURL string, createdAt time.Time) (Course, error)
	// UpdateURL clears the title, which belonged to the old link.
	UpdateURL(ctx context.Context, id int64, courseURL string) (Course, error)
	UpdateTitle(ctx context.Context, id int64, title string) error
	Get(ctx context.Context, id int64) (Course, error)
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context) ([]Course, error)
}

type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

func (service *Service) List(ctx context.Context) ([]Course, error) {
	return service.store.List(ctx)
}

func (service *Service) Get(ctx context.Context, id int64) (Course, error) {
	return service.store.Get(ctx, id)
}

func (service *Service) Add(ctx context.Context, courseURL string) (Course, error) {
	normalized, err := normalizeURL(courseURL)
	if err != nil {
		return Course{}, err
	}
	return service.store.Create(ctx, normalized, service.now())
}

func (service *Service) ChangeURL(ctx context.Context, id int64, courseURL string) (Course, error) {
	normalized, err := normalizeURL(courseURL)
	if err != nil {
		return Course{}, err
	}
	return service.store.UpdateURL(ctx, id, normalized)
}

func (service *Service) RememberTitle(ctx context.Context, id int64, title string) error {
	return service.store.UpdateTitle(ctx, id, title)
}

func (service *Service) Delete(ctx context.Context, id int64) error {
	return service.store.Delete(ctx, id)
}

// normalizeURL keeps only the portal and slug, so the same course pasted from a lecture page is not saved twice.
func normalizeURL(courseURL string) (string, error) {
	ref, err := udemy.ParseCourseURL(courseURL)
	if err != nil {
		return "", fmt.Errorf("save course link %q: %w", courseURL, err)
	}
	return ref.URL(), nil
}
