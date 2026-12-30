package archive

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/library"
)

var (
	ErrCourseNotFound     = errors.New("no such course")
	ErrCourseBusy         = errors.New("the course is busy")
	ErrAlreadyQueued      = errors.New("the course is already on its way to or from Drive")
	ErrNotQueued          = errors.New("the course is not on its way to or from Drive")
	ErrAccountChanged     = errors.New("the Google account changed on the way")
	ErrFileChanged        = errors.New("a file kept changing while it was being sent")
	ErrUnfinishedDownload = errors.New("a file is not fully downloaded")
	ErrCatalogChanged     = errors.New("the course was changed on Drive on the way; try again")
	errNotReadable        = errors.New("the file cannot be read from any position")
)

type State string

const (
	StateQueued    State = "queued"
	StateRunning   State = "running"
	StateDone      State = "done"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
)

type Direction string

const (
	DirectionUpload   Direction = "upload"
	DirectionDownload Direction = "download"
)

func (state State) IsActive() bool { return state == StateQueued || state == StateRunning }

type Run struct {
	CourseID         string
	Direction        Direction
	State            State
	TotalFiles       int
	SentFiles        int
	SkippedFiles     int
	TotalBytes       int64
	SentBytes        int64
	FinishedChapters int
	CurrentFile      string
	Failure          string
}

type Summary struct {
	CourseID         string
	Title            string
	SizeBytes        int64
	ArchivedChapters int
	TotalChapters    int
	AwayChapters     int
	HasChanges       bool
	IsHere           bool
	HasCover         bool
}

type Store interface {
	Checksums(ctx context.Context, courseID string) (map[string]Checksum, error)
	SaveChecksum(ctx context.Context, courseID, path string, checksum Checksum) error
	Archived(ctx context.Context, email string) ([]Catalog, error)
	SaveArchived(ctx context.Context, email string, catalog Catalog) error
	ForgetArchived(ctx context.Context, email, courseID string) error
}

type Account interface {
	View(ctx context.Context) (googleaccount.View, error)
	Usage(ctx context.Context) (googleaccount.Account, error)
}

type FileGate interface {
	TryLock() bool
	Unlock()
}

type Deps struct {
	Catalog     *library.Catalog
	Files       fs.FS
	Local       Local
	Vault       Vault
	Store       Store
	Account     Account
	BusyWith    func(courseID string) string
	FileGate    FileGate
	RetryDelays []time.Duration
	Now         func() time.Time
	Logger      *slog.Logger

	LocalFreeBytes     func() (int64, error)
	AfterChapter       func(ctx context.Context) error
	AfterLibraryChange func(ctx context.Context) error
}

type job struct {
	run      Run
	course   library.Course
	chapters []string
	restored []string
	email    string
	shelf    Shelf
	cancel   context.CancelFunc
}

type Service struct {
	deps  Deps
	wake  map[Direction]chan struct{}
	mutex sync.Mutex
	jobs  []*job

	removing map[string]bool

	coverMutex sync.Mutex
	// covers holds those fetched from Drive, by their MD5.
	covers map[string][]byte
}

func NewService(deps Deps) *Service {
	if deps.FileGate == nil {
		deps.FileGate = &sync.RWMutex{}
	}
	return &Service{deps: deps, removing: map[string]bool{}, covers: map[string][]byte{}, wake: map[Direction]chan struct{}{
		DirectionUpload:   make(chan struct{}, 1),
		DirectionDownload: make(chan struct{}, 1),
	}}
}

func (service *Service) Plan(ctx context.Context, courseID string) (Plan, error) {
	email, err := service.email(ctx)
	if err != nil {
		return Plan{}, err
	}
	found, err := service.survey(ctx, courseID)
	if err != nil {
		return Plan{}, err
	}
	if err := service.remember(ctx, email, courseID, found.catalog.Verified(found.stored)); err != nil {
		return Plan{}, err
	}
	account, err := service.deps.Account.Usage(ctx)
	if err != nil {
		return Plan{}, err
	}
	plan := found.plan()
	plan.Downloads = found.downloadable()
	if plan.LocalFreeBytes, err = service.localFreeBytes(); err != nil {
		return Plan{}, err
	}
	if account.QuotaBytes != nil {
		free := max(0, *account.QuotaBytes-account.UsedBytes)
		plan.FreeBytes = &free
	}
	return plan, nil
}

func (service *Service) Start(ctx context.Context, courseID string, chapters []string) (Run, error) {
	course, err := service.course(courseID)
	if err != nil {
		return Run{}, err
	}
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
	pending, err := plan.Select(chapters)
	if err != nil {
		return Run{}, err
	}
	if err := service.checkDownloaded(course, chapters); err != nil {
		return Run{}, err
	}
	if plan.FreeBytes != nil && pending > *plan.FreeBytes {
		return Run{}, googleaccount.ErrDriveFull
	}
	return service.enqueue(&job{
		run:      Run{CourseID: courseID, Direction: DirectionUpload, State: StateQueued, TotalBytes: pending},
		course:   course,
		chapters: slices.Compact(slices.Sorted(slices.Values(chapters))),
		email:    email,
	})
}

func (service *Service) Cancel(courseID string) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	for _, queued := range service.jobs {
		if queued.run.CourseID != courseID || !queued.run.State.IsActive() {
			continue
		}
		if queued.run.State == StateQueued {
			queued.run.State = StateCancelled
			return nil
		}
		queued.cancel()
		return nil
	}
	return fmt.Errorf("%w: %s", ErrNotQueued, courseID)
}

func (service *Service) Runs() []Run {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	runs := make([]Run, len(service.jobs))
	for position, queued := range service.jobs {
		runs[position] = queued.run
	}
	return runs
}

func (service *Service) Archived(ctx context.Context) ([]Summary, error) {
	email, err := service.email(ctx)
	if errors.Is(err, googleaccount.ErrNotSignedIn) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	catalogs, err := service.deps.Store.Archived(ctx, email)
	if err != nil {
		return nil, err
	}
	var summaries []Summary
	for _, catalog := range catalogs {
		course, err := service.course(catalog.Course.ID)
		summary := catalog.summary()
		if err == nil {
			err = service.compareWithLocal(ctx, course, catalog, &summary)
		}
		if err != nil && !errors.Is(err, ErrCourseNotFound) {
			return nil, err
		}
		if summary.ArchivedChapters > 0 {
			summaries = append(summaries, summary)
		}
	}
	return summaries, nil
}

func (service *Service) Run(ctx context.Context) error {
	var lanes sync.WaitGroup
	lanes.Go(func() { service.work(ctx, DirectionUpload, service.archive) })
	lanes.Go(func() { service.work(ctx, DirectionDownload, service.download) })
	lanes.Go(func() { service.refreshAfterSignIn(ctx) })
	lanes.Wait()
	return nil
}

func (service *Service) work(ctx context.Context, direction Direction, transfer func(ctx context.Context, running *job) error) {
	for ctx.Err() == nil {
		if next, runCtx, found := service.next(ctx, direction); found {
			err := service.throughOutages(runCtx, next, transfer)
			if len(next.restored) > 0 && ctx.Err() == nil {
				err = errors.Join(err, service.refreshLibrary(ctx, next.run.CourseID))
			}
			service.finish(runCtx, next, err)
			next.cancel()
			continue
		}
		select {
		case <-ctx.Done():
		case <-service.wake[direction]:
		}
	}
}

func (service *Service) refreshLibrary(ctx context.Context, courseID string) error {
	err := service.deps.AfterLibraryChange(ctx)
	if err != nil {
		service.deps.Logger.Error("the library was not refreshed", "course", courseID, "err", err)
	}
	return err
}

func (service *Service) course(courseID string) (library.Course, error) {
	course, found := service.deps.Catalog.Current().Course(courseID)
	if !found {
		return library.Course{}, fmt.Errorf("%w: %s", ErrCourseNotFound, courseID)
	}
	if _, err := fs.Stat(service.deps.Files, course.Dir); errors.Is(err, fs.ErrNotExist) {
		return library.Course{}, fmt.Errorf("%w: %s is gone from this machine", ErrCourseNotFound, course.Dir)
	} else if err != nil {
		return library.Course{}, fmt.Errorf("look for %s: %w", course.Dir, err)
	}
	return course, nil
}

func (service *Service) email(ctx context.Context) (string, error) {
	view, err := service.deps.Account.View(ctx)
	if err != nil {
		return "", err
	}
	if view.State != googleaccount.StateSignedIn {
		return "", googleaccount.ErrNotSignedIn
	}
	return view.Email, nil
}

func (service *Service) checkAccount(ctx context.Context, expected string) error {
	email, err := service.email(ctx)
	if err != nil {
		return err
	}
	if email != expected {
		return ErrAccountChanged
	}
	return nil
}

func (service *Service) checkIdle(courseID string) error {
	if reason := service.deps.BusyWith(courseID); reason != "" {
		return fmt.Errorf("%w: %s", ErrCourseBusy, reason)
	}
	return nil
}

func (service *Service) checkDownloaded(course library.Course, chapters []string) error {
	unfinished, err := coursefiles.UnfinishedDownloads(service.deps.Files, course.Dir)
	if err != nil {
		return err
	}
	for _, file := range unfinished {
		if slices.Contains(chapters, coursefiles.ChapterOf(file.Path)) {
			return fmt.Errorf("%w: %s", ErrUnfinishedDownload, file.Path)
		}
	}
	return nil
}

func (service *Service) enqueue(added *job) (Run, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.removing[added.run.CourseID] {
		return Run{}, fmt.Errorf("%w: chapters are being removed", ErrCourseBusy)
	}
	isSameCourse := func(known *job) bool { return known.run.CourseID == added.run.CourseID }
	if index := slices.IndexFunc(service.jobs, isSameCourse); index >= 0 && service.jobs[index].run.State.IsActive() {
		return Run{}, ErrAlreadyQueued
	}
	service.jobs = append(slices.DeleteFunc(service.jobs, isSameCourse), added)
	select {
	case service.wake[added.run.Direction] <- struct{}{}:
	default:
	}
	return added.run, nil
}

func (service *Service) next(ctx context.Context, direction Direction) (*job, context.Context, bool) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	index := slices.IndexFunc(service.jobs, func(queued *job) bool { return queued.run.State == StateQueued && queued.run.Direction == direction })
	if index < 0 {
		return nil, nil, false
	}
	next := service.jobs[index]
	runCtx, cancel := context.WithCancel(ctx)
	next.run.State, next.cancel = StateRunning, cancel
	return next, runCtx, true
}

func (service *Service) finish(ctx context.Context, finished *job, err error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	finished.run.CurrentFile = ""
	switch {
	case err == nil:
		finished.run.State = StateDone
	case ctx.Err() != nil:
		finished.run.State = StateCancelled
	default:
		service.deps.Logger.Error("a Drive transfer failed", "direction", finished.run.Direction, "course", finished.run.CourseID, "err", err)
		finished.run.State, finished.run.Failure = StateFailed, err.Error()
	}
}

func (service *Service) update(running *job, change func(run *Run)) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	change(&running.run)
}

func (catalog Catalog) summary() Summary {
	chapters := len(catalog.Chapters())
	summary := Summary{CourseID: catalog.Course.ID, Title: catalog.Course.Title, ArchivedChapters: chapters, TotalChapters: chapters, AwayChapters: chapters}
	_, summary.HasCover = catalog.cover()
	for _, file := range catalog.Files {
		if coursefiles.ChapterOf(file.Path) != "" {
			summary.SizeBytes += file.SizeBytes
		}
	}
	return summary
}

func (service *Service) compareWithLocal(ctx context.Context, course library.Course, catalog Catalog, summary *Summary) error {
	files, checksums, err := service.local(ctx, course)
	if err != nil {
		return err
	}
	here, err := chaptersHere(service.deps.Files, course.Dir)
	if err != nil {
		return err
	}
	stored := make([]StoredFile, len(catalog.Files))
	for position, file := range catalog.Files {
		stored[position] = StoredFile{PathKey: PathKey(file.Path), SizeBytes: file.SizeBytes, MD5: file.MD5}
	}
	plan := Compare(files, checksums, catalog, stored)
	summary.IsHere = true
	for _, chapter := range catalog.Chapters() {
		if here[chapter] {
			summary.AwayChapters--
		}
	}
	for _, chapter := range plan.Chapters {
		summary.HasChanges = summary.HasChanges || chapter.HasChanges
		if !chapter.IsArchived {
			summary.TotalChapters++
		}
	}
	return nil
}

func (service *Service) local(ctx context.Context, course library.Course) ([]coursefiles.File, map[string]Checksum, error) {
	files, err := coursefiles.List(service.deps.Files, course.Dir)
	if err != nil {
		return nil, nil, err
	}
	checksums, err := service.deps.Store.Checksums(ctx, course.ID)
	if err != nil {
		return nil, nil, err
	}
	return files, checksums, nil
}

func (service *Service) remember(ctx context.Context, email, courseID string, verified Catalog) error {
	if len(verified.Files) == 0 {
		return service.deps.Store.ForgetArchived(ctx, email, courseID)
	}
	return service.deps.Store.SaveArchived(ctx, email, verified)
}
