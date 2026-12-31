package transcode

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
)

// Measured with libx265 -preset fast on Apple Silicon: 1080p lectures encode at 3.5–4x realtime.
const assumedRealtimeSpeed = 3.5

// paceKnownAfter is how long a run goes before its pace says how long the rest takes.
const paceKnownAfter = 10 * time.Minute

type Deps struct {
	Catalog *library.Catalog
	Prober  Prober
	Encoder Encoder
	Files   Files
	Skips   SkipStore
	Savings SavingStore
	Leases  LeaseStore
	History HistoryStore
	// Queue remembers unfinished runs across restarts; nil forgets them.
	Queue QueueStore
	// Comparer and Machines serve the machines that help with encoding.
	Comparer Comparer
	Machines MachineStore
	// Staged keeps the encodes waiting to be merged.
	Staged StagedStore
	// Events is the history of the machines helping.
	Events EventStore
	// EncodeArguments are the ffmpeg output options a helping machine encodes with, the same as this server's.
	EncodeArguments []string
	Logger          *slog.Logger
	// Now is the clock leases expire by; nil means time.Now.
	Now func() time.Time

	StartGate sync.Locker
}

// Service compresses one course at a time; the others wait in the order they were started.
type Service struct {
	deps          Deps
	wake          chan struct{}
	mutex         sync.Mutex
	runs          map[string]*Run
	work          map[string]*courseWork
	queue         []string
	running       string
	cancelRunning context.CancelFunc
	cache         mediaCache
	resurvey      chan struct{}
	// remoteDone wakes a run waiting on videos other machines leased, when one is settled or given back.
	remoteDone chan struct{}
	// renewEvery is how often a held lease is extended, and retryEvery how often a run waiting on
	// other machines checks for leases they let expire; tests shorten both.
	renewEvery time.Duration
	retryEvery time.Duration
	// claims are what each machine works on, by the machine's name.
	claims      map[string]*machineClaim
	connections map[string]*connection
	askedFrom   map[string][]time.Time
	// stagedIn is the run that counted each staged video, by its path, until it is merged or discarded.
	stagedIn map[string]*Run
	// staging makes staging, merging and discarding happen one at a time.
	staging sync.Mutex
	// uploads are the encodes machines are sending, or sent and may ask about again.
	uploads map[uploadKey]*remoteUpload
}

// courseWork is a queued or running course's plan and what has become of its videos.
type courseWork struct {
	plan Plan
	// settled are the videos whose result is counted in the run, whichever machine encoded them.
	settled map[string]bool
	// serverOnly are videos a helping machine failed on, so this server encodes them itself.
	serverOnly map[string]bool
	// startedAt is when the course left the queue, with settledAtStart of video done by other machines before.
	startedAt      time.Time
	settledAtStart time.Duration
}

func NewService(deps Deps) *Service {
	if deps.StartGate == nil {
		deps.StartGate = &sync.Mutex{}
	}
	if deps.Queue == nil {
		deps.Queue = noQueueStore{}
	}
	return &Service{
		deps: deps, wake: make(chan struct{}, 1), runs: map[string]*Run{}, work: map[string]*courseWork{},
		cache: mediaCache{entries: map[string]cachedMedia{}}, resurvey: make(chan struct{}, 1), remoteDone: make(chan struct{}, 1),
		renewEvery: leaseRenewal, retryEvery: leaseRetry, claims: map[string]*machineClaim{}, connections: map[string]*connection{}, askedFrom: map[string][]time.Time{}, stagedIn: map[string]*Run{},
		uploads: map[uploadKey]*remoteUpload{},
	}
}

func (service *Service) Plan(ctx context.Context, courseID string) (Plan, error) {
	course, ok := service.deps.Catalog.Current().Course(courseID)
	if !ok {
		return Plan{}, fmt.Errorf("%w: %s", ErrCourseNotFound, courseID)
	}
	var plan Plan
	for _, chapter := range course.Chapters {
		for _, lecture := range chapter.Lectures {
			if lecture.VideoPath == "" {
				continue
			}
			if err := service.addToPlan(ctx, &plan, lecture); err != nil {
				return Plan{}, err
			}
		}
	}
	share, err := service.expectedShareAfter(ctx, course.Dir)
	if err != nil {
		service.deps.Logger.Warn("planning without a learned size estimate", "course", course.Dir, "err", err)
	}
	plan.ShareAfter = share
	return plan, nil
}

func (service *Service) addToPlan(ctx context.Context, plan *Plan, lecture library.Lecture) error {
	media, probeErr := service.probe(ctx, lecture.VideoPath)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	kind, err := service.classify(ctx, lecture.VideoPath, media, probeErr == nil)
	if err != nil {
		return err
	}
	switch kind {
	case videoUnreadable:
		service.deps.Logger.Warn("not compressing unreadable video", "path", lecture.VideoPath, "err", probeErr)
		plan.Unreadable++
	case videoHEVC:
		plan.AlreadyHEVC++
	case videoOtherCodec:
		plan.OtherCodec++
	case videoNotWorthIt:
		plan.NotWorthIt++
	case videoStaged:
		plan.Staged++
	case videoPending:
		plan.Candidates = append(plan.Candidates, Candidate{LectureID: lecture.ID, LectureTitle: lecture.Title, Path: lecture.VideoPath, Media: media})
	}
	return nil
}

type videoKind int

const (
	videoPending videoKind = iota
	videoHEVC
	videoOtherCodec
	videoNotWorthIt
	videoStaged
	videoUnreadable
)

// classify tells what compressing a video would do; only an H.264 video not already found not worth it is pending.
func (service *Service) classify(ctx context.Context, path string, media Media, isReadable bool) (videoKind, error) {
	switch {
	case !isReadable:
		return videoUnreadable, nil
	case media.Codec == HEVCCodec:
		return videoHEVC, nil
	case media.Codec != H264Codec:
		return videoOtherCodec, nil
	}
	skip, found, err := service.deps.Skips.Find(ctx, path)
	if err != nil {
		return videoPending, fmt.Errorf("look up skipped %s: %w", path, err)
	}
	if found && skip.SizeBytes == media.SizeBytes {
		return videoNotWorthIt, nil
	}
	isStaged, err := service.isStaged(ctx, path)
	if err != nil {
		return videoPending, err
	}
	if isStaged {
		return videoStaged, nil
	}
	return videoPending, nil
}

// Summarize counts what is left to compress in a course without asking ffprobe; videos the survey has not read are Unchecked.
func (service *Service) Summarize(ctx context.Context, course library.Course) (Summary, error) {
	var summary Summary
	for _, chapter := range course.Chapters {
		for _, lecture := range chapter.Lectures {
			if lecture.VideoPath == "" {
				continue
			}
			summary.Videos++
			info, err := service.deps.Files.Stat(lecture.VideoPath)
			if err != nil {
				continue
			}
			cached, ok := service.cache.lookup(lecture.VideoPath, info)
			if !ok {
				summary.Unchecked++
				continue
			}
			kind, err := service.classify(ctx, lecture.VideoPath, cached.media, cached.probeErr == nil)
			if err != nil {
				return Summary{}, err
			}
			switch kind {
			case videoPending:
				summary.Pending++
			case videoStaged:
				summary.Staged++
			case videoHEVC, videoOtherCodec, videoNotWorthIt, videoUnreadable:
			}
		}
	}
	return summary, nil
}

// Start plans the course again, since files may have changed since it was shown, and queues it.
func (service *Service) Start(ctx context.Context, courseID string, chapters []string) (Run, error) {
	service.deps.StartGate.Lock()
	defer service.deps.StartGate.Unlock()
	if run, ok := service.Status(courseID); ok && run.State.IsActive() {
		return Run{}, fmt.Errorf("%w: %s", ErrAlreadyQueued, courseID)
	}
	course, ok := service.deps.Catalog.Current().Course(courseID)
	if !ok {
		return Run{}, fmt.Errorf("%w: %s", ErrCourseNotFound, courseID)
	}
	if err := checkChapters(course, chapters); err != nil {
		return Run{}, err
	}
	plan, err := service.Plan(ctx, courseID)
	if err != nil {
		return Run{}, err
	}
	plan.Candidates = plan.only(chapters)
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if run, ok := service.runs[courseID]; ok && run.State.IsActive() {
		return Run{}, fmt.Errorf("%w: %s", ErrAlreadyQueued, courseID)
	}
	run := &Run{CourseID: courseID, State: StateQueued, Total: len(plan.Candidates)}
	if run.Total == 0 {
		run.State = StateDone
	}
	service.runs[courseID] = run
	if run.State == StateQueued {
		service.work[courseID] = &courseWork{plan: plan, settled: map[string]bool{}, serverOnly: map[string]bool{}}
		if err := service.deps.Queue.Save(ctx, QueuedCourse{CourseID: courseID, Chapters: chapters}); err != nil {
			service.deps.Logger.Warn("this compression will not carry on after a restart", "course", courseID, "err", err)
		}
		service.queue = append(service.queue, courseID)
		service.signalWork()
	}
	return cloneRun(run), nil
}

func (service *Service) Cancel(ctx context.Context, courseID string) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	run, ok := service.runs[courseID]
	if !ok || !run.State.IsActive() {
		return fmt.Errorf("%w: %s", ErrNotQueued, courseID)
	}
	// Only a cancel asked for forgets the course: one cut short by the server stopping carries on at the next start.
	service.forgetQueued(ctx, courseID)
	if run.State == StateRunning {
		service.cancelRunning()
		return nil
	}
	service.queue = slices.DeleteFunc(service.queue, func(queued string) bool { return queued == courseID })
	delete(service.work, courseID)
	run.State = StateCancelled
	return nil
}

func (service *Service) Status(courseID string) (Run, bool) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	run, ok := service.runs[courseID]
	if !ok {
		return Run{}, false
	}
	clone := cloneRun(run)
	if work, ok := service.work[courseID]; ok && run.State == StateRunning {
		clone.Remaining = work.remaining(service.now())
	}
	return clone, true
}

func (service *Service) Run(ctx context.Context) error {
	// Leases this server held when it stopped belong to encodes that are gone.
	if err := service.deps.Leases.ReleaseClaim(ctx, serverClaim); err != nil {
		service.deps.Logger.Warn("leases of the last run left to expire", "err", err)
	}
	service.resumeQueue(ctx)
	for ctx.Err() == nil {
		if courseID, work, runCtx, ok := service.nextCourse(ctx); ok {
			service.compressCourse(runCtx, courseID, work)
			continue
		}
		select {
		case <-ctx.Done():
		case <-service.wake:
		}
	}
	return nil
}

func (service *Service) nextCourse(ctx context.Context) (string, *courseWork, context.Context, bool) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if len(service.queue) == 0 {
		return "", nil, nil, false
	}
	courseID := service.queue[0]
	service.queue = service.queue[1:]
	runCtx, cancel := context.WithCancel(ctx)
	service.cancelRunning = cancel
	service.running = courseID
	service.runs[courseID].State = StateRunning
	work := service.work[courseID]
	work.startedAt = service.now()
	work.settledAtStart, _ = work.lengths()
	return courseID, work, runCtx, true
}

func (service *Service) compressCourse(ctx context.Context, courseID string, work *courseWork) {
	for _, candidate := range work.plan.Candidates {
		if ctx.Err() != nil {
			break
		}
		service.compressUnlessElsewhere(ctx, courseID, candidate)
	}
	// Another machine's results are counted as they come in; a video it gives up or lets expire, or whose encode was
	// discarded, is encoded here.
	for {
		elsewhere := service.unsettledOrFinish(ctx, courseID, work)
		if len(elsewhere) == 0 {
			return
		}
		for _, candidate := range elsewhere {
			service.compressUnlessElsewhere(ctx, courseID, candidate)
		}
		if service.isAllSettled(work) {
			continue
		}
		select {
		case <-ctx.Done():
		case <-service.remoteDone:
		case <-time.After(service.retryEvery):
		}
	}
}

// unsettledOrFinish returns the videos without a result, or ends the run when there are none or it was cancelled. Both
// happen under one lock, so a video discarded meanwhile either is seen or finds the run over.
func (service *Service) unsettledOrFinish(ctx context.Context, courseID string, work *courseWork) []Candidate {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if unsettled := work.unsettled(); len(unsettled) > 0 && ctx.Err() == nil {
		return unsettled
	}
	run := service.runs[courseID]
	run.Current = nil
	run.State = StateDone
	if ctx.Err() != nil {
		run.State = StateCancelled
	} else {
		service.forgetQueued(ctx, courseID)
	}
	delete(service.work, courseID)
	service.running = ""
	service.cancelRunning()
	service.cancelRunning = nil
	return nil
}

func (service *Service) isAllSettled(work *courseWork) bool {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	return len(work.unsettled()) == 0
}

// lengths sums how long the settled videos play, and all of them.
func (work *courseWork) lengths() (settled, all time.Duration) {
	for _, candidate := range work.plan.Candidates {
		all += candidate.Media.Duration
		if work.settled[candidate.Path] {
			settled += candidate.Media.Duration
		}
	}
	return settled, all
}

// remaining guesses how long the rest takes at the pace since the start, or gives zero while it is too early to tell.
func (work *courseWork) remaining(now time.Time) time.Duration {
	elapsed := now.Sub(work.startedAt)
	settled, all := work.lengths()
	done := settled - work.settledAtStart
	if elapsed < paceKnownAfter || done <= 0 {
		return 0
	}
	return time.Duration(float64(elapsed) * float64(all-settled) / float64(done))
}

func (work *courseWork) unsettled() []Candidate {
	return slices.DeleteFunc(slices.Clone(work.plan.Candidates), func(candidate Candidate) bool { return work.settled[candidate.Path] })
}

// settle counts a video's result in its run, once, whichever machine encoded it.
func (service *Service) settle(courseID string, candidate Candidate, result fileResult) {
	if result.kind == fileCancelled {
		return
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	work, ok := service.work[courseID]
	if !ok || work.settled[candidate.Path] {
		return
	}
	work.settled[candidate.Path] = true
	result.applyTo(service.runs[courseID], candidate)
	if result.kind == fileStaged {
		service.stagedIn[candidate.Path] = service.runs[courseID]
	}
}

func (service *Service) isSettled(courseID, path string) bool {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	work, ok := service.work[courseID]
	return ok && work.settled[path]
}

func (service *Service) update(courseID string, change func(run *Run)) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	change(service.runs[courseID])
}

func (service *Service) signalWork() {
	select {
	case service.wake <- struct{}{}:
	default:
	}
}

func cloneRun(run *Run) Run {
	clone := *run
	clone.Skipped = slices.Clone(run.Skipped)
	clone.Failed = slices.Clone(run.Failed)
	if run.Current != nil {
		current := *run.Current
		clone.Current = &current
	}
	return clone
}
