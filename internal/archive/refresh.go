package archive

import (
	"context"
	"errors"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

const (
	parallelCatalogs     = 4
	signInCheckInterval  = time.Minute
	refreshRetryInterval = 10 * time.Minute
)

func (service *Service) Refresh(ctx context.Context) error {
	email, err := service.email(ctx)
	if err != nil {
		return err
	}
	known, err := service.deps.Store.Archived(ctx, email)
	if err != nil {
		return err
	}
	onDrive, err := service.deps.Vault.Courses(ctx)
	if err != nil {
		return err
	}
	for _, catalog := range known {
		if slices.Contains(onDrive, catalog.Course.ID) || service.latestRun(catalog.Course.ID).State.IsActive() {
			continue
		}
		if err := service.checkAccount(ctx, email); err != nil {
			return err
		}
		if err := service.deps.Store.ForgetArchived(ctx, email, catalog.Course.ID); err != nil {
			return err
		}
	}
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(parallelCatalogs)
	for _, courseID := range onDrive {
		group.Go(func() error {
			err := service.refreshCourse(groupCtx, email, courseID)
			if errors.Is(err, ErrUnreadableCatalog) || errors.Is(err, ErrNewerCatalog) || errors.Is(err, ErrSeveralCatalogs) {
				service.deps.Logger.Warn("a course on Drive was not refreshed", "course", courseID, "err", err)
				return nil
			}
			return err
		})
	}
	return group.Wait()
}

func (service *Service) refreshCourse(ctx context.Context, email, courseID string) error {
	before := service.latestRun(courseID)
	if before.State.IsActive() {
		return nil
	}
	shelf, err := service.deps.Vault.Open(ctx, CatalogCourse{ID: courseID})
	if err != nil {
		return err
	}
	catalog, isFound, err := readCatalog(ctx, shelf)
	if err != nil || !isFound {
		return err
	}
	if err := catalog.checkCourse(courseID); err != nil {
		return err
	}
	if err := service.checkAccount(ctx, email); err != nil {
		return err
	}
	if service.latestRun(courseID) != before {
		return nil
	}
	return service.remember(ctx, email, courseID, catalog.Verified(shelf.Files()))
}

func (service *Service) latestRun(courseID string) Run {
	for _, run := range service.Runs() {
		if run.CourseID == courseID {
			return run
		}
	}
	return Run{}
}

func (service *Service) refreshAfterSignIn(ctx context.Context) {
	ticker := time.NewTicker(signInCheckInterval)
	defer ticker.Stop()
	var refreshedEmail string
	var failedAt time.Time
	for {
		email, err := service.email(ctx)
		switch {
		case errors.Is(err, googleaccount.ErrNotSignedIn):
			refreshedEmail, failedAt = "", time.Time{}
		case err != nil:
			service.deps.Logger.Warn("the Google account could not be read", "err", err)
		case email != refreshedEmail && time.Since(failedAt) >= refreshRetryInterval:
			if err := service.Refresh(ctx); err == nil {
				refreshedEmail = email
			} else if ctx.Err() == nil {
				failedAt = time.Now()
				service.deps.Logger.Warn("the courses on Drive were not refreshed", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
