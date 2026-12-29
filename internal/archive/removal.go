package archive

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
)

const (
	removingDir = ".removing"
	removedDir  = ".removed"
)

type Removal struct {
	Chapters   int
	FreedBytes int64
}

func (service *Service) Remove(ctx context.Context, courseID string, chapters []string) (Removal, error) {
	if len(chapters) == 0 {
		return Removal{}, ErrNoChapters
	}
	course, err := service.course(courseID)
	if err != nil {
		return Removal{}, err
	}
	if err := service.reserve(courseID); err != nil {
		return Removal{}, err
	}
	defer service.release(courseID)
	email, err := service.email(ctx)
	if err != nil {
		return Removal{}, err
	}
	found, err := service.survey(ctx, courseID)
	if err != nil {
		return Removal{}, err
	}
	if err := service.remember(ctx, email, courseID, found.catalog.Verified(found.stored)); err != nil {
		return Removal{}, err
	}
	leaving := removal{files: service.deps.Files, local: service.deps.Local, courseDir: course.Dir}
	chapters = slices.Compact(slices.Sorted(slices.Values(chapters)))
	removed, err := service.takeOutOfLibrary(ctx, email, leaving, found, chapters)
	if removed.Chapters == 0 {
		return Removal{}, err
	}
	leftover := errors.Join(leaving.purge(), service.stagingOf(found.catalog).clear(), service.refreshLibrary(context.WithoutCancel(ctx), courseID))
	if leftover != nil {
		service.deps.Logger.Warn("chapters were removed but not everything was tidied up", "course", courseID, "err", leftover)
	}
	if err != nil {
		return removed, fmt.Errorf("removed %d of %d chapters: %w", removed.Chapters, len(chapters), err)
	}
	return removed, nil
}

func (service *Service) reserve(courseID string) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.removing[courseID] {
		return fmt.Errorf("%w: chapters are being removed", ErrCourseBusy)
	}
	if slices.ContainsFunc(service.jobs, func(known *job) bool { return known.run.CourseID == courseID && known.run.State.IsActive() }) {
		return ErrAlreadyQueued
	}
	service.removing[courseID] = true
	return nil
}

func (service *Service) release(courseID string) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	delete(service.removing, courseID)
}

func (service *Service) takeOutOfLibrary(ctx context.Context, email string, leaving removal, found survey, chapters []string) (Removal, error) {
	if !service.deps.FileGate.TryLock() {
		return Removal{}, fmt.Errorf("%w: other work is starting, try again", ErrCourseBusy)
	}
	defer service.deps.FileGate.Unlock()
	if err := errors.Join(service.checkAccount(ctx, email), service.checkIdle(found.catalog.Course.ID)); err != nil {
		return Removal{}, err
	}
	sizes := make([]int64, len(chapters))
	for position, chapter := range chapters {
		if !found.here[chapter] {
			return Removal{}, fmt.Errorf("%w: %q", ErrUnknownChapter, chapter)
		}
		var err error
		if sizes[position], err = leaving.check(leaving.courseDir, chapter, found); err != nil {
			return Removal{}, err
		}
	}
	if err := leaving.purge(); err != nil {
		return Removal{}, err
	}
	var removed Removal
	var takeErr error
	for position, chapter := range chapters {
		if takeErr = leaving.take(chapter, found); takeErr != nil {
			break
		}
		removed.Chapters++
		removed.FreedBytes += sizes[position]
	}
	if err := errors.Join(leaving.tidy(), service.deps.Catalog.Rescan()); err != nil {
		service.deps.Logger.Warn("the library was not read again after a removal", "course", leaving.courseDir, "err", err)
	}
	return removed, takeErr
}

type removal struct {
	files     fs.FS
	local     Local
	courseDir string
}

func (leaving removal) check(parentDir, chapter string, found survey) (sizeBytes int64, err error) {
	present, err := listEverything(leaving.files, parentDir, chapter)
	if err != nil {
		return 0, err
	}
	for _, file := range present {
		sizeBytes += file.SizeBytes
	}
	return sizeBytes, checkRemovable(chapter, present, found.checksums, found.catalog, found.stored)
}

func (leaving removal) take(chapter string, found survey) error {
	original, held := path.Join(leaving.courseDir, chapter), path.Join(leaving.courseDir, removingDir)
	if err := leaving.move(original, held, chapter); err != nil {
		return err
	}
	if _, err := leaving.check(held, chapter, found); err != nil {
		return errors.Join(err, leaving.putBack(chapter))
	}
	if err := leaving.move(path.Join(held, chapter), path.Join(leaving.courseDir, removedDir), chapter); err != nil {
		return errors.Join(err, leaving.putBack(chapter))
	}
	return nil
}

func (leaving removal) move(source, targetDir, chapter string) error {
	if err := leaving.local.MkdirAll(targetDir, restoredFolder); err != nil {
		return fmt.Errorf("make a folder to remove %s: %w", chapter, err)
	}
	if err := leaving.local.Rename(source, path.Join(targetDir, chapter)); err != nil {
		return fmt.Errorf("take %s out of the library: %w", chapter, err)
	}
	return nil
}

func (leaving removal) putBack(chapter string) error {
	if err := leaving.local.Rename(path.Join(leaving.courseDir, removingDir, chapter), path.Join(leaving.courseDir, chapter)); err != nil {
		return fmt.Errorf("put %s back: %w", chapter, err)
	}
	return nil
}

func (leaving removal) purge() error {
	if err := leaving.local.RemoveAll(path.Join(leaving.courseDir, removedDir)); err != nil {
		return fmt.Errorf("delete the removed chapters: %w", err)
	}
	return nil
}

func (leaving removal) tidy() error {
	held := path.Join(leaving.courseDir, removingDir)
	isInUse, err := hasEntries(leaving.files, held)
	if errors.Is(err, fs.ErrNotExist) || isInUse {
		return nil
	}
	if err != nil {
		return err
	}
	if err := leaving.local.Remove(held); err != nil {
		return fmt.Errorf("remove the empty folder %s: %w", held, err)
	}
	return nil
}

func SettleRemovals(files fs.FS, local Local, logger *slog.Logger) error {
	courses, err := fs.ReadDir(files, ".")
	if err != nil {
		return fmt.Errorf("look for unfinished removals: %w", err)
	}
	var failures []error
	for _, course := range courses {
		if !course.IsDir() || strings.HasPrefix(course.Name(), ".") {
			continue
		}
		failures = append(failures, removal{files: files, local: local, courseDir: course.Name()}.settle(logger))
	}
	return errors.Join(failures...)
}

func (leaving removal) settle(logger *slog.Logger) error {
	held, err := fs.ReadDir(leaving.files, path.Join(leaving.courseDir, removingDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("look for unfinished removals in %s: %w", leaving.courseDir, err)
	}
	failures := []error{leaving.purge()}
	for _, chapter := range held {
		original := path.Join(leaving.courseDir, chapter.Name())
		isTaken, err := isTaken(leaving.files, leaving.local, original)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if isTaken {
			logger.Warn("a chapter from an interrupted removal stays hidden, its place is taken", "chapter", original)
			continue
		}
		if err := leaving.local.Remove(original); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, fmt.Errorf("replace the empty folder %s: %w", original, err))
			continue
		}
		failures = append(failures, leaving.putBack(chapter.Name()))
	}
	return errors.Join(append(failures, leaving.tidy())...)
}
