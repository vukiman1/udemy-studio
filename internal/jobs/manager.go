package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	jobIDBytes         = 8
	subscriberBuffer   = 32
	interruptedMessage = "interrupted because the server stopped"
)

type Downloader interface {
	Download(ctx context.Context, job Job, token secret.Secret, onEvent func(Event)) error
}

type TokenSource interface {
	Token(ctx context.Context, host string) (secret.Secret, error)
}

type Store interface {
	Save(ctx context.Context, job Job) error
	List(ctx context.Context) ([]Job, error)
}

type Deps struct {
	Downloader Downloader
	Tokens     TokenSource
	Store      Store
	Logger     *slog.Logger
	Now        func() time.Time
	// OnChapterDone runs while a job goes on, so a finished chapter can be offered at once.
	OnChapterDone func(ctx context.Context, job Job)
	// OnFinished runs for every job that ends of its own accord, but not for one cut short by the server stopping.
	OnFinished    func(ctx context.Context, job Job)
	ClassifyError func(err error) ErrorKind
	StartGate     sync.Locker
}

type Manager struct {
	deps        Deps
	wake        chan struct{}
	mutex       sync.Mutex
	jobs        map[string]*Job
	cancels     map[string]context.CancelFunc
	details     map[string]*Detail
	subscribers map[chan Job]struct{}
}

func NewManager(deps Deps) *Manager {
	if deps.StartGate == nil {
		deps.StartGate = &sync.Mutex{}
	}
	return &Manager{
		deps:        deps,
		wake:        make(chan struct{}, 1),
		jobs:        map[string]*Job{},
		cancels:     map[string]context.CancelFunc{},
		details:     map[string]*Detail{},
		subscribers: map[chan Job]struct{}{},
	}
}

func (manager *Manager) Restore(ctx context.Context) error {
	stored, err := manager.deps.Store.List(ctx)
	if err != nil {
		return fmt.Errorf("load jobs: %w", err)
	}
	for _, job := range stored {
		switch job.Status {
		case StatusRunning:
			job.finish(StatusFailed, interruptedMessage, ErrorKindInterrupted, manager.now())
			if err := manager.deps.Store.Save(ctx, job); err != nil {
				return fmt.Errorf("mark job %s interrupted: %w", job.ID, err)
			}
		case StatusQueued, StatusSucceeded, StatusFailed, StatusCancelled:
		}
		manager.jobs[job.ID] = &job
	}
	manager.signalWork()
	return nil
}

func (manager *Manager) Submit(ctx context.Context, request Request) (Job, error) {
	manager.deps.StartGate.Lock()
	defer manager.deps.StartGate.Unlock()
	if err := request.validate(); err != nil {
		return Job{}, err
	}
	id, err := newJobID()
	if err != nil {
		return Job{}, err
	}
	job := Job{ID: id, Request: request, Status: StatusQueued, CreatedAt: *manager.now()}
	if err := manager.deps.Store.Save(ctx, job); err != nil {
		return Job{}, fmt.Errorf("save job %s: %w", id, err)
	}
	tracked := job
	manager.mutex.Lock()
	manager.jobs[id] = &tracked
	manager.mutex.Unlock()
	manager.publish(job)
	manager.signalWork()
	return job, nil
}

func (manager *Manager) Cancel(ctx context.Context, id string) error {
	manager.mutex.Lock()
	job, ok := manager.jobs[id]
	if !ok {
		manager.mutex.Unlock()
		return fmt.Errorf("%w: %s", ErrJobNotFound, id)
	}
	if job.Status.IsFinished() {
		manager.mutex.Unlock()
		return fmt.Errorf("%w: %s is %s", ErrJobFinished, id, job.Status)
	}
	if cancel, running := manager.cancels[id]; running {
		manager.mutex.Unlock()
		cancel()
		return nil
	}
	job.finish(StatusCancelled, "", "", manager.now())
	cancelled := cloneJob(job)
	manager.mutex.Unlock()
	if err := manager.deps.Store.Save(ctx, cancelled); err != nil {
		manager.mutex.Lock()
		job.Status, job.FinishedAt = StatusQueued, nil
		manager.mutex.Unlock()
		manager.signalWork()
		return fmt.Errorf("save job %s: %w", id, err)
	}
	manager.publish(cancelled)
	return nil
}

func (manager *Manager) List() []Job {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	jobs := make([]Job, 0, len(manager.jobs))
	for _, job := range manager.jobs {
		jobs = append(jobs, cloneJob(job))
	}
	slices.SortFunc(jobs, func(left, right Job) int { return right.CreatedAt.Compare(left.CreatedAt) })
	return jobs
}

func (manager *Manager) Subscribe() (<-chan Job, func()) {
	updates := make(chan Job, subscriberBuffer)
	manager.mutex.Lock()
	manager.subscribers[updates] = struct{}{}
	manager.mutex.Unlock()
	return updates, func() {
		manager.mutex.Lock()
		delete(manager.subscribers, updates)
		manager.mutex.Unlock()
	}
}

func (manager *Manager) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if id, ok := manager.nextQueued(); ok {
			manager.run(ctx, id)
			continue
		}
		select {
		case <-ctx.Done():
		case <-manager.wake:
		}
	}
	return nil
}

func (manager *Manager) nextQueued() (string, bool) {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	var oldest *Job
	for _, job := range manager.jobs {
		if job.Status == StatusQueued && (oldest == nil || job.CreatedAt.Before(oldest.CreatedAt)) {
			oldest = job
		}
	}
	if oldest == nil {
		return "", false
	}
	return oldest.ID, true
}

func (manager *Manager) applyToDetail(id string, event Event) {
	if event.Kind == EventCourseStarted {
		manager.details[id] = newDetail(event.Plan)
		return
	}
	if detail, ok := manager.details[id]; ok {
		detail.apply(event)
	}
}

func (manager *Manager) Detail(id string) (Detail, error) {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	if _, ok := manager.jobs[id]; !ok {
		return Detail{}, fmt.Errorf("%w: %s", ErrJobNotFound, id)
	}
	detail, ok := manager.details[id]
	if !ok {
		return Detail{}, fmt.Errorf("%w: %s", ErrNoDetail, id)
	}
	return detail.clone(), nil
}

func (manager *Manager) signalWork() {
	select {
	case manager.wake <- struct{}{}:
	default:
	}
}

func (manager *Manager) run(ctx context.Context, id string) {
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	manager.mutex.Lock()
	job, ok := manager.jobs[id]
	if !ok || job.Status != StatusQueued {
		manager.mutex.Unlock()
		return
	}
	job.Status, job.StartedAt = StatusRunning, manager.now()
	manager.cancels[id] = cancel
	started := cloneJob(job)
	manager.mutex.Unlock()
	manager.persistAndLog(ctx, started)

	err := manager.download(jobCtx, started)

	manager.mutex.Lock()
	delete(manager.cancels, id)
	finishedAt := manager.now()
	switch {
	case err == nil:
		job.finish(StatusSucceeded, "", "", finishedAt)
	case ctx.Err() != nil:
		job.finish(StatusFailed, interruptedMessage, ErrorKindInterrupted, finishedAt)
	case jobCtx.Err() != nil:
		job.finish(StatusCancelled, "", "", finishedAt)
	default:
		job.finish(StatusFailed, err.Error(), manager.classify(err), finishedAt)
	}
	finished := cloneJob(job)
	manager.mutex.Unlock()
	manager.persistAndLog(context.WithoutCancel(ctx), finished)
	if manager.deps.OnFinished != nil && finished.ErrorKind != ErrorKindInterrupted {
		manager.deps.OnFinished(ctx, finished)
	}
}

func (manager *Manager) classify(err error) ErrorKind {
	if manager.deps.ClassifyError == nil {
		return ErrorKindOther
	}
	return manager.deps.ClassifyError(err)
}

func (manager *Manager) download(ctx context.Context, job Job) error {
	token, err := manager.deps.Tokens.Token(ctx, job.Request.Host())
	if err != nil {
		return err
	}
	return manager.deps.Downloader.Download(ctx, job, token, func(event Event) {
		manager.mutex.Lock()
		current := manager.jobs[job.ID]
		current.apply(event)
		manager.applyToDetail(job.ID, event)
		snapshot := cloneJob(current)
		manager.mutex.Unlock()
		manager.persistAndLog(context.WithoutCancel(ctx), snapshot)
		if event.Kind == EventChapterDone && manager.deps.OnChapterDone != nil {
			manager.deps.OnChapterDone(ctx, snapshot)
		}
	})
}

// A running job lives in memory, so its state is still published when saving it fails.
func (manager *Manager) persistAndLog(ctx context.Context, job Job) {
	if err := manager.deps.Store.Save(ctx, job); err != nil {
		manager.deps.Logger.Error("save job state", "job", job.ID, "status", job.Status, "err", err)
	}
	manager.publish(job)
}

// A subscriber that falls behind is closed rather than skipped, so it reconnects and reloads every job instead of missing a final state.
func (manager *Manager) publish(job Job) {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	for subscriber := range manager.subscribers {
		select {
		case subscriber <- job:
		default:
			delete(manager.subscribers, subscriber)
			close(subscriber)
		}
	}
}

func (manager *Manager) now() *time.Time {
	moment := manager.deps.Now().UTC()
	return &moment
}

func cloneJob(job *Job) Job {
	clone := *job
	clone.Failures = slices.Clone(job.Failures)
	return clone
}

func newJobID() (string, error) {
	random := make([]byte, jobIDBytes)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate job id: %w", err)
	}
	return hex.EncodeToString(random), nil
}
