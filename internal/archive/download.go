package archive

import (
	"context"
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

const reservedLocalBytes = 1 << 30

var (
	ErrLocalDiskFull   = errors.New("not enough free space on this machine")
	ErrChapterAppeared = errors.New("the chapter is already on this machine")
	ErrDamagedDownload = errors.New("the download differs from what was sent")
)

func (service *Service) StartDownload(ctx context.Context, courseID string, chapters []string) (Run, error) {
	if err := service.checkIdle(courseID); err != nil {
		return Run{}, err
	}
	email, err := service.email(ctx)
	if err != nil {
		return Run{}, err
	}
	plan, err := service.Plan(ctx, courseID)
	if err != nil {
		return Run{}, err
	}
	pendingBytes, err := SelectDownloads(plan.Downloads, chapters)
	if err != nil {
		return Run{}, err
	}
	if pendingBytes > plan.LocalFreeBytes {
		return Run{}, ErrLocalDiskFull
	}
	return service.enqueue(&job{
		run:      Run{CourseID: courseID, Direction: DirectionDownload, State: StateQueued, TotalBytes: pendingBytes},
		chapters: slices.Compact(slices.Sorted(slices.Values(chapters))),
		email:    email,
	})
}

func (service *Service) localFreeBytes() (int64, error) {
	free, err := service.deps.LocalFreeBytes()
	return max(0, free-reservedLocalBytes), err
}

func (service *Service) checkMayDownload(ctx context.Context, running *job) error {
	return errors.Join(service.checkAccount(ctx, running.email), service.checkIdle(running.run.CourseID))
}

func (service *Service) stagingOf(catalog Catalog) staging {
	return staging{files: service.deps.Files, local: service.deps.Local, courseDir: catalog.Course.Dir}
}

func (service *Service) download(ctx context.Context, running *job) error {
	if err := service.checkMayDownload(ctx, running); err != nil {
		return err
	}
	found, err := service.survey(ctx, running.run.CourseID)
	if err != nil {
		return err
	}
	remaining := slices.DeleteFunc(slices.Clone(running.chapters), func(chapter string) bool { return slices.Contains(running.restored, chapter) })
	pendingBytes, err := SelectDownloads(found.downloadable(), remaining)
	if err != nil {
		return err
	}
	staged := service.stagingOf(found.catalog)
	shared, err := service.missingShared(found, staged.courseDir)
	if err != nil {
		return err
	}
	freeBytes, err := service.localFreeBytes()
	if err != nil {
		return err
	}
	if pendingBytes > freeBytes {
		return ErrLocalDiskFull
	}
	running.shelf = found.shelf
	service.update(running, func(run *Run) {
		*run = Run{CourseID: run.CourseID, Direction: run.Direction, State: StateRunning, FinishedChapters: len(running.restored)}
		for _, file := range found.catalog.Files {
			if slices.Contains(shared, file) || slices.Contains(remaining, coursefiles.ChapterOf(file.Path)) {
				run.TotalFiles++
				run.TotalBytes += file.SizeBytes
			}
		}
	})
	if err := service.restoreShared(ctx, running, found, staged, shared); err != nil {
		return err
	}
	for _, chapter := range remaining {
		if err := service.checkMayDownload(ctx, running); err != nil {
			return err
		}
		if err := service.restoreChapter(ctx, running, found, staged, chapter); err != nil {
			return err
		}
	}
	return staged.clear()
}

func (service *Service) missingShared(found survey, courseDir string) ([]CatalogFile, error) {
	onDrive := found.catalog.locate(found.stored)
	var missing []CatalogFile
	for _, file := range chapterFiles(found.catalog, "") {
		_, err := service.deps.Local.Lstat(path.Join(courseDir, file.Path))
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("look for %s: %w", file.Path, err)
		}
		if !file.isIntactIn(onDrive) {
			service.deps.Logger.Warn("a course file is not on Drive any more", "course", found.catalog.Course.ID, "path", file.Path)
			continue
		}
		missing = append(missing, file)
	}
	return missing, nil
}

func (service *Service) restoreShared(ctx context.Context, running *job, found survey, staged staging, shared []CatalogFile) error {
	if err := service.fetchFiles(ctx, running, found, staged, shared); err != nil {
		return err
	}
	checksums, err := staged.checksums(shared)
	if err != nil {
		return err
	}
	for _, file := range shared {
		isInstalled, err := staged.installShared(file.Path)
		if err != nil {
			return err
		}
		if !isInstalled {
			delete(checksums, file.Path)
		}
	}
	return service.saveChecksums(ctx, found.catalog.Course.ID, checksums)
}

func (service *Service) restoreChapter(ctx context.Context, running *job, found survey, staged staging, chapter string) error {
	files := chapterFiles(found.catalog, chapter)
	if err := staged.prune(chapter, files); err != nil {
		return err
	}
	if err := service.fetchFiles(ctx, running, found, staged, files); err != nil {
		return err
	}
	if err := staged.checkComplete(chapter, files); err != nil {
		return err
	}
	checksums, err := staged.checksums(files)
	if err != nil {
		return err
	}
	if err := staged.install(chapter); err != nil {
		return err
	}
	running.restored = append(running.restored, chapter)
	finishing := context.WithoutCancel(ctx)
	err = errors.Join(service.saveChecksums(finishing, found.catalog.Course.ID, checksums), service.deps.AfterChapter(finishing))
	service.update(running, func(run *Run) { run.FinishedChapters = len(running.restored) })
	return err
}

func (service *Service) fetchFiles(ctx context.Context, running *job, found survey, staged staging, files []CatalogFile) error {
	onDrive := found.catalog.locate(found.stored)
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(parallelFiles)
	for _, file := range files {
		group.Go(func() error {
			return service.fetchFile(groupCtx, running, staged, file, onDrive[PathKey(file.Path)].ID)
		})
	}
	return group.Wait()
}

func (service *Service) fetchFile(ctx context.Context, running *job, staged staging, file CatalogFile, fileID string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	isFetched, err := staged.holds(file)
	if err != nil {
		return err
	}
	if isFetched {
		service.update(running, func(run *Run) {
			run.SkippedFiles++
			run.TotalBytes -= file.SizeBytes
		})
		return nil
	}
	for attempt := 1; ; attempt++ {
		sum, err := service.receive(ctx, running, staged, file, fileID)
		if err != nil {
			return fmt.Errorf("download %s: %w", file.Path, err)
		}
		if sum == file.MD5 {
			service.update(running, func(run *Run) { run.SentFiles++ })
			return nil
		}
		if attempt == maxFileAttempts {
			return fmt.Errorf("%w: %s", ErrDamagedDownload, file.Path)
		}
		service.update(running, func(run *Run) { run.TotalBytes += file.SizeBytes })
	}
}

func (service *Service) receive(ctx context.Context, running *job, staged staging, file CatalogFile, fileID string) (string, error) {
	opened, err := staged.create(file.Path)
	if err != nil {
		return "", err
	}
	service.update(running, func(run *Run) { run.CurrentFile = file.Path })
	hash := md5.New() //nolint:gosec // reason: Drive reports MD5, it is not used for security
	err = running.shelf.Get(ctx, Download{
		FileID:     fileID,
		SizeBytes:  file.SizeBytes,
		Into:       io.MultiWriter(opened, hash),
		OnReceived: func(delta int64) { service.update(running, func(run *Run) { run.SentBytes += delta }) },
	})
	if err == nil {
		err = opened.Sync()
	}
	return hex.EncodeToString(hash.Sum(nil)), errors.Join(err, opened.Close())
}

func (service *Service) saveChecksums(ctx context.Context, courseID string, checksums map[string]Checksum) error {
	for filePath, checksum := range checksums {
		if err := service.deps.Store.SaveChecksum(ctx, courseID, filePath, checksum); err != nil {
			return err
		}
	}
	return nil
}
