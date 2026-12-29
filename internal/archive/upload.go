package archive

import (
	"cmp"
	"context"
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

const (
	parallelFiles   = 4
	maxFileAttempts = 2
)

type survey struct {
	shelf     Shelf
	files     []coursefiles.File
	checksums map[string]Checksum
	catalog   Catalog
	stored    []StoredFile
	here      map[string]bool
	staged    map[string]int64
}

func (found survey) plan() Plan {
	return Compare(found.files, found.checksums, found.catalog, found.stored)
}

func (found survey) downloadable() []DownloadChapter {
	return Downloadable(found.catalog, found.stored, found.staged, func(chapter string) bool { return found.here[chapter] })
}

type sentFile struct {
	recorded CatalogFile
	stored   StoredFile
}

func (service *Service) survey(ctx context.Context, courseID string) (survey, error) {
	course, err := service.course(courseID)
	isHere := err == nil
	if err != nil && !errors.Is(err, ErrCourseNotFound) {
		return survey{}, err
	}
	described := CatalogCourse{ID: courseID, Dir: course.Dir, Title: course.Title}
	shelf, err := service.deps.Vault.Open(ctx, described)
	if err != nil {
		return survey{}, err
	}
	catalog, isFound, err := readCatalog(ctx, shelf)
	if err != nil {
		return survey{}, err
	}
	found := survey{shelf: shelf, catalog: catalog, stored: shelf.Files()}
	switch {
	case isHere:
		found.catalog.Course = described
		found.files, found.checksums, err = service.local(ctx, course)
	case !isFound:
		return survey{}, fmt.Errorf("%w: %s", ErrCourseNotFound, courseID)
	default:
		err = catalog.checkCourse(courseID)
	}
	if err != nil {
		return survey{}, err
	}
	if found.here, err = chaptersHere(service.deps.Files, found.catalog.Course.Dir); err != nil {
		return survey{}, err
	}
	found.staged, err = service.stagingOf(found.catalog).sizes()
	return found, err
}

func (service *Service) throughOutages(ctx context.Context, running *job, transfer func(ctx context.Context, running *job) error) error {
	for _, delay := range service.deps.RetryDelays {
		err := transfer(ctx, running)
		if !errors.Is(err, googleaccount.ErrUnreachable) {
			return err
		}
		service.update(running, func(run *Run) { run.Failure = err.Error() })
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return transfer(ctx, running)
}

func (service *Service) archive(ctx context.Context, running *job) error {
	if err := service.checkIdle(running.course.ID); err != nil {
		return err
	}
	found, err := service.survey(ctx, running.course.ID)
	if err != nil {
		return err
	}
	pending, err := found.plan().Select(running.chapters)
	if err != nil {
		return err
	}
	if err := service.checkDownloaded(running.course, running.chapters); err != nil {
		return err
	}
	running.shelf = found.shelf
	groups := append([]string{""}, running.chapters...)
	service.update(running, func(run *Run) {
		*run = Run{CourseID: running.course.ID, Direction: DirectionUpload, State: StateRunning, TotalBytes: pending}
		for _, file := range found.files {
			if slices.Contains(groups, coursefiles.ChapterOf(file.Path)) {
				run.TotalFiles++
			}
		}
	})
	for _, chapter := range groups {
		if err := service.checkAccount(ctx, running.email); err != nil {
			return err
		}
		if err := service.archiveChapter(ctx, running, &found, chapter); err != nil {
			return err
		}
	}
	return nil
}

func (service *Service) archiveChapter(ctx context.Context, running *job, found *survey, chapter string) error {
	previous := chapterFiles(found.catalog, chapter)
	sendErr := service.sendChapter(ctx, running, found, chapter)
	verified := found.catalog.Verified(found.stored)
	rememberErr := service.remember(context.WithoutCancel(ctx), running.email, running.course.ID, verified)
	if err := errors.Join(sendErr, rememberErr); err != nil {
		return err
	}
	service.trashReplaced(ctx, *found, previous)
	return nil
}

func (service *Service) sendChapter(ctx context.Context, running *job, found *survey, chapter string) error {
	sent, err := service.sendFiles(ctx, running, *found, chapter)
	recorded := make([]CatalogFile, len(sent))
	for position, file := range sent {
		found.stored = slices.DeleteFunc(found.stored, func(known StoredFile) bool { return known.ID == file.stored.ID })
		found.stored = append(found.stored, file.stored)
		recorded[position] = file.recorded
	}
	if err != nil {
		return err
	}
	recorded = append(recorded, onlyOnDrive(*found, chapter, recorded)...)
	updated := found.catalog.WithChapter(chapter, recorded, service.deps.Now().UTC())
	if slices.Equal(chapterFiles(found.catalog, chapter), chapterFiles(updated, chapter)) {
		return nil
	}
	latest, isFound, err := readCatalog(ctx, found.shelf)
	if err != nil {
		return err
	}
	if !isFound && len(found.catalog.Files) > 0 {
		return fmt.Errorf("%w: studio.json is missing", ErrCatalogChanged)
	}
	latest.Course = found.catalog.Course
	merged := latest.WithChapter(chapter, recorded, updated.ArchivedAt)
	theirs, ours := chapterFiles(latest, chapter), chapterFiles(merged, chapter)
	if !slices.Equal(theirs, chapterFiles(found.catalog, chapter)) && !slices.Equal(theirs, ours) {
		return fmt.Errorf("%w: %s", ErrCatalogChanged, cmp.Or(chapter, latest.Course.Title))
	}
	raw, err := merged.Encode()
	if err != nil {
		return err
	}
	if err := found.shelf.WriteCatalog(ctx, raw); err != nil {
		return err
	}
	found.catalog = merged
	return nil
}

func readCatalog(ctx context.Context, shelf Shelf) (catalog Catalog, isFound bool, err error) {
	raw, isFound, err := shelf.ReadCatalog(ctx)
	if err != nil || !isFound {
		return Catalog{Format: CatalogFormat}, false, err
	}
	catalog, err = DecodeCatalog(raw)
	return catalog, true, err
}

func (service *Service) trashReplaced(ctx context.Context, found survey, previous []CatalogFile) {
	for _, file := range previous {
		if slices.ContainsFunc(found.catalog.Files, func(kept CatalogFile) bool { return kept.Path == file.Path }) {
			continue
		}
		for _, stored := range found.stored {
			if stored.PathKey != PathKey(file.Path) {
				continue
			}
			if err := found.shelf.Trash(ctx, stored.ID); err != nil {
				service.deps.Logger.Warn("a replaced file stays on Drive", "course", found.catalog.Course.ID, "path", file.Path, "err", err)
			}
		}
	}
}

func (service *Service) sendFiles(ctx context.Context, running *job, found survey, chapter string) ([]sentFile, error) {
	onDrive := found.catalog.locate(found.stored)
	var files []coursefiles.File
	for _, file := range found.files {
		if coursefiles.ChapterOf(file.Path) == chapter {
			files = append(files, file)
		}
	}
	results := make([]sentFile, len(files))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(parallelFiles)
	for position, file := range files {
		group.Go(func() error {
			var err error
			results[position], err = service.sendFile(groupCtx, running, file, found.checksums[file.Path], onDrive)
			return err
		})
	}
	err := group.Wait()
	return slices.DeleteFunc(results, func(result sentFile) bool { return result.stored.ID == "" }), err
}

func (service *Service) sendFile(ctx context.Context, running *job, file coursefiles.File, known Checksum, onDrive map[string]StoredFile) (sentFile, error) {
	result := sentFile{stored: onDrive[PathKey(file.Path)]}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	opened, err := service.deps.Files.Open(path.Join(running.course.Dir, file.Path))
	if err != nil {
		return result, fmt.Errorf("open %s: %w", file.Path, err)
	}
	defer func() { _ = opened.Close() }()
	checksum, err := service.checksum(ctx, running.course.ID, file.Path, opened, known)
	if err != nil {
		return result, err
	}
	if result.stored.MD5 == checksum.MD5 {
		result.recorded = CatalogFile{Path: file.Path, SizeBytes: checksum.SizeBytes, MD5: checksum.MD5}
		wasPending := !isStored(file, known, onDrive)
		service.update(running, func(run *Run) {
			run.SkippedFiles++
			run.TotalBytes -= pendingBytes(file, wasPending)
		})
		return result, nil
	}
	for attempt := 1; ; attempt++ {
		stored, err := service.put(ctx, running, file.Path, opened, checksum.SizeBytes, result.stored.ID)
		if err != nil {
			return result, err
		}
		result.stored = stored
		if stored.MD5 != checksum.MD5 {
			if checksum, err = service.checksum(ctx, running.course.ID, file.Path, opened, Checksum{}); err != nil {
				return result, err
			}
		}
		if stored.MD5 == checksum.MD5 {
			result.recorded = CatalogFile{Path: file.Path, SizeBytes: checksum.SizeBytes, MD5: checksum.MD5}
			service.update(running, func(run *Run) { run.SentFiles++ })
			return result, nil
		}
		if attempt == maxFileAttempts {
			return result, fmt.Errorf("%w: %s", ErrFileChanged, file.Path)
		}
		service.update(running, func(run *Run) { run.TotalBytes += checksum.SizeBytes })
	}
}

func (service *Service) put(ctx context.Context, running *job, filePath string, opened fs.File, sizeBytes int64, replacedID string) (StoredFile, error) {
	content, isSeekable := opened.(io.ReaderAt)
	if !isSeekable {
		return StoredFile{}, fmt.Errorf("%w: %s", errNotReadable, filePath)
	}
	service.update(running, func(run *Run) { run.CurrentFile = filePath })
	return running.shelf.Put(ctx, Upload{
		ReplacesID:  replacedID,
		Path:        filePath,
		ContentType: coursefiles.ContentType(filePath),
		Content:     content,
		SizeBytes:   sizeBytes,
		OnSent:      func(delta int64) { service.update(running, func(run *Run) { run.SentBytes += delta }) },
	})
}

func (service *Service) checksum(ctx context.Context, courseID, filePath string, opened fs.File, known Checksum) (Checksum, error) {
	info, err := opened.Stat()
	if err != nil {
		return Checksum{}, fmt.Errorf("read the size of %s: %w", filePath, err)
	}
	if known.isOf(coursefiles.File{SizeBytes: info.Size(), ModifiedAt: info.ModTime()}) {
		return known, nil
	}
	content, isSeekable := opened.(io.ReaderAt)
	if !isSeekable {
		return Checksum{}, fmt.Errorf("%w: %s", errNotReadable, filePath)
	}
	sum, err := md5Of(io.NewSectionReader(content, 0, info.Size()))
	if err != nil {
		return Checksum{}, fmt.Errorf("read %s: %w", filePath, err)
	}
	computed := Checksum{SizeBytes: info.Size(), ModifiedAt: info.ModTime(), MD5: sum}
	return computed, service.deps.Store.SaveChecksum(ctx, courseID, filePath, computed)
}

func md5Of(content io.Reader) (string, error) {
	hash := md5.New() //nolint:gosec // reason: Drive reports MD5, it is not used for security
	_, err := io.Copy(hash, content)
	return hex.EncodeToString(hash.Sum(nil)), err
}

func onlyOnDrive(found survey, chapter string, recorded []CatalogFile) []CatalogFile {
	onDrive := found.catalog.locate(found.stored)
	return slices.DeleteFunc(chapterFiles(found.catalog, chapter), func(file CatalogFile) bool {
		isStillHere := slices.ContainsFunc(recorded, func(sent CatalogFile) bool { return sent.Path == file.Path || sent.MD5 == file.MD5 })
		return isStillHere || onDrive[PathKey(file.Path)].MD5 != file.MD5
	})
}

func chapterFiles(catalog Catalog, chapter string) []CatalogFile {
	return catalog.without(func(file CatalogFile) bool { return coursefiles.ChapterOf(file.Path) != chapter }).Files
}
