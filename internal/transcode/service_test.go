package transcode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
)

const (
	shrinks      = "course/01 - Intro/001 Shrinks.mp4"
	drifts       = "course/01 - Intro/002 Drifts.mp4"
	alreadyH265  = "course/01 - Intro/003 Already.mp4"
	grows        = "course/01 - Intro/004 Grows.mp4"
	unfinished   = "course/01 - Intro/005 Unfinished.mp4"
	mpeg4        = "course/01 - Intro/006 Mpeg4.mp4"
	h264Codec    = "h264"
	deep         = "course/02 - Deep/007 Deep.mp4"
	introChapter = "01 - Intro"
	deepChapter  = "02 - Deep"
	waitStep     = 5 * time.Millisecond
	waitLimit    = 2 * time.Second
)

// fakeVideos stands in for ffprobe, ffmpeg and the library directory, keyed by library path.
type fakeVideos struct {
	mutex    sync.Mutex
	probes   int
	media    map[string]Media
	encodeAs map[string]Media
	blockOn  string
	// unblock lets the encode of blockOn go ahead; until it is closed that encode waits for a cancel.
	unblock chan struct{}
	skips   map[string]Skip
	// ssim is what comparing frames of any encode with its original scores.
	ssim     []float64
	savings  []Saving
	sumError error
}

func (videos *fakeVideos) Probe(_ context.Context, path string) (Media, error) {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	videos.probes++
	media, ok := videos.media[path]
	if !ok {
		return Media{}, fs.ErrNotExist
	}
	return media, nil
}

func (videos *fakeVideos) Encode(ctx context.Context, source, target string, _ func(time.Duration)) error {
	if source == videos.blockOn {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-videos.unblock:
		}
	}
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	videos.media[target] = videos.encodeAs[source]
	return nil
}

// fileInfo gives a fake video the size of its media, the one property the cache keys on that changes on replacement.
type fileInfo struct{ size int64 }

func (info fileInfo) Name() string       { return "" }
func (info fileInfo) Size() int64        { return info.size }
func (info fileInfo) Mode() fs.FileMode  { return 0 }
func (info fileInfo) ModTime() time.Time { return time.Time{} }
func (info fileInfo) IsDir() bool        { return false }
func (info fileInfo) Sys() any           { return nil }

func (videos *fakeVideos) Stat(path string) (fs.FileInfo, error) {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	if path == unfinished {
		return fileInfo{size: 1}, nil
	}
	media, ok := videos.media[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return fileInfo{size: media.SizeBytes}, nil
}

func (videos *fakeVideos) Rename(oldPath, newPath string) error {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	videos.media[newPath] = videos.media[oldPath]
	delete(videos.media, oldPath)
	return nil
}

// WriteFrom takes an upload; once closed, the file probes as the original's encode at the size written.
func (videos *fakeVideos) WriteFrom(path string, offset int64) (io.WriteCloser, error) {
	return &fakeUpload{videos: videos, path: path, offset: offset}, nil
}

type fakeUpload struct {
	videos *fakeVideos
	path   string
	offset int64
	bytes.Buffer
}

func (upload *fakeUpload) Close() error {
	upload.videos.mutex.Lock()
	defer upload.videos.mutex.Unlock()
	original := path.Join(path.Dir(upload.path), strings.TrimSuffix(strings.TrimPrefix(path.Base(upload.path), "."), remoteSuffix))
	encoded := upload.videos.encodeAs[original]
	encoded.SizeBytes = upload.offset + int64(upload.Len())
	upload.videos.media[upload.path] = encoded
	return nil
}

func (videos *fakeVideos) CompareFrames(_ context.Context, _, _ string, at []time.Duration) ([]float64, error) {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	if len(at) != ssimSamples {
		return nil, fmt.Errorf("compared %d frames, want %d", len(at), ssimSamples)
	}
	return slices.Clone(videos.ssim), nil
}

func (videos *fakeVideos) MkdirAll(string, fs.FileMode) error { return nil }

func (videos *fakeVideos) Remove(path string) error {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	if _, ok := videos.media[path]; !ok {
		return fs.ErrNotExist
	}
	delete(videos.media, path)
	return nil
}

func (videos *fakeVideos) Find(_ context.Context, path string) (Skip, bool, error) {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	skip, ok := videos.skips[path]
	return skip, ok, nil
}

func (videos *fakeVideos) Save(_ context.Context, skip Skip) error {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	videos.skips[skip.Path] = skip
	return nil
}

type fakeSavings struct{ videos *fakeVideos }

func (savings fakeSavings) Save(_ context.Context, saving Saving) error {
	savings.videos.mutex.Lock()
	defer savings.videos.mutex.Unlock()
	savings.videos.savings = append(savings.videos.savings, saving)
	return nil
}

func (savings fakeSavings) CourseTotals(_ context.Context, courseDir string) (SizeTotals, error) {
	return savings.totals(courseDir), savings.videos.sumError
}

func (savings fakeSavings) AllTotals(context.Context) (SizeTotals, error) {
	return savings.totals(""), nil
}

func (savings fakeSavings) totals(courseDir string) SizeTotals {
	savings.videos.mutex.Lock()
	defer savings.videos.mutex.Unlock()
	var totals SizeTotals
	for _, saving := range savings.videos.savings {
		if courseDir == "" || saving.CourseDir == courseDir {
			totals.BytesBefore += saving.BytesBefore
			totals.BytesAfter += saving.BytesAfter
		}
	}
	return totals
}

// fakeLeases keeps leases in memory with the same rules as the SQLite store.
type fakeLeases struct {
	mutex   sync.Mutex
	held    map[string]Lease
	history []HistoryEntry
}

func newFakeLeases() *fakeLeases { return &fakeLeases{held: map[string]Lease{}} }

func (leases *fakeLeases) Acquire(_ context.Context, lease Lease, now time.Time) (Lease, bool, error) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	if holder, ok := leases.held[lease.Path]; ok && holder.ClaimID != lease.ClaimID && holder.ExpiresAt.After(now) {
		return holder, false, nil
	}
	leases.held[lease.Path] = lease
	return lease, true, nil
}

func (leases *fakeLeases) Renew(_ context.Context, path, claimID string, expiresAt, now time.Time) (bool, error) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	holder, ok := leases.held[path]
	if !ok || holder.ClaimID != claimID || !holder.ExpiresAt.After(now) {
		return false, nil
	}
	holder.ExpiresAt = expiresAt
	leases.held[path] = holder
	return true, nil
}

func (leases *fakeLeases) RenewClaim(_ context.Context, claimID string, expiresAt, now time.Time) (int, error) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	renewed := 0
	for path, holder := range leases.held {
		if holder.ClaimID == claimID && holder.ExpiresAt.After(now) {
			holder.ExpiresAt = expiresAt
			leases.held[path] = holder
			renewed++
		}
	}
	return renewed, nil
}

func (leases *fakeLeases) Find(_ context.Context, path string) (Lease, bool, error) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	lease, ok := leases.held[path]
	return lease, ok, nil
}

func (leases *fakeLeases) Release(_ context.Context, path, claimID string) error {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	if holder, ok := leases.held[path]; ok && holder.ClaimID == claimID {
		delete(leases.held, path)
	}
	return nil
}

func (leases *fakeLeases) ReleaseClaim(_ context.Context, claimID string) error {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	maps.DeleteFunc(leases.held, func(_ string, lease Lease) bool { return lease.ClaimID == claimID })
	return nil
}

func (leases *fakeLeases) ReleaseWorker(_ context.Context, worker string) error {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	maps.DeleteFunc(leases.held, func(_ string, lease Lease) bool { return lease.Worker == worker })
	return nil
}

func (leases *fakeLeases) ListClaim(_ context.Context, claimID string, now time.Time) ([]Lease, error) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	var claimed []Lease
	for _, lease := range leases.held {
		if lease.ClaimID == claimID && lease.ExpiresAt.After(now) {
			claimed = append(claimed, lease)
		}
	}
	return claimed, nil
}

func (leases *fakeLeases) TotalsByWorker(context.Context) (map[string]WorkerTotals, error) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	totals := map[string]WorkerTotals{}
	for _, entry := range leases.history {
		total := totals[entry.Worker]
		total.Videos++
		total.BytesBefore += entry.BytesBefore
		total.BytesAfter += entry.BytesAfter
		totals[entry.Worker] = total
	}
	return totals, nil
}

func (leases *fakeLeases) Record(_ context.Context, entry HistoryEntry) error {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	leases.history = append(leases.history, entry)
	return nil
}

// give hands a video to another claim, as when a machine helping the server leased it.
func (leases *fakeLeases) give(path, claimID, worker string) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	leases.held[path] = Lease{Path: path, ClaimID: claimID, Worker: worker, ExpiresAt: time.Now().Add(time.Hour)}
}

func (leases *fakeLeases) snapshot() (map[string]Lease, []HistoryEntry) {
	leases.mutex.Lock()
	defer leases.mutex.Unlock()
	return maps.Clone(leases.held), slices.Clone(leases.history)
}

func (videos *fakeVideos) snapshot() map[string]Media {
	videos.mutex.Lock()
	defer videos.mutex.Unlock()
	return maps.Clone(videos.media)
}

func newFakeVideos() *fakeVideos {
	minute := time.Minute
	return &fakeVideos{
		media: map[string]Media{
			shrinks:     {Codec: h264Codec, Duration: minute, SizeBytes: 1000},
			drifts:      {Codec: h264Codec, Duration: minute, SizeBytes: 1000},
			alreadyH265: {Codec: HEVCCodec, Duration: minute, SizeBytes: 500},
			grows:       {Codec: h264Codec, Duration: minute, SizeBytes: 300},
			mpeg4:       {Codec: "mpeg4", Duration: minute, SizeBytes: 900},
		},
		encodeAs: map[string]Media{
			shrinks: {Codec: HEVCCodec, Duration: minute + 100*time.Millisecond, SizeBytes: 400},
			drifts:  {Codec: HEVCCodec, Duration: minute + 2*time.Second, SizeBytes: 400},
			grows:   {Codec: HEVCCodec, Duration: minute, SizeBytes: 300},
		},
		skips:   map[string]Skip{},
		unblock: make(chan struct{}),
		ssim:    slices.Repeat([]float64{0.99}, ssimSamples),
	}
}

func startService(t *testing.T, videos *fakeVideos, extraVideos ...string) (*Service, string) {
	t.Helper()
	return startServiceWithLeases(t, videos, newFakeLeases(), extraVideos...)
}

func startServiceWithLeases(t *testing.T, videos *fakeVideos, leases *fakeLeases, extraVideos ...string) (*Service, string) {
	t.Helper()
	service, courseID, _ := runService(t, videos, leases, &fakeQueue{}, extraVideos...)
	return service, courseID
}

// runService starts a server over the videos and stores given; stop ends it as a shutdown does.
func runService(t *testing.T, videos *fakeVideos, leases *fakeLeases, queue *fakeQueue, extraVideos ...string) (service *Service, courseID string, stop func()) {
	t.Helper()
	files := fstest.MapFS{}
	for _, path := range append([]string{shrinks, drifts, alreadyH265, grows, unfinished, mpeg4}, extraVideos...) {
		files[path] = &fstest.MapFile{}
	}
	catalog, err := library.NewCatalog(files)
	if err != nil {
		t.Fatalf("NewCatalog: %v", err)
	}
	service = NewService(Deps{
		Catalog: catalog, Prober: videos, Encoder: videos, Files: videos, Skips: videos, Savings: fakeSavings{videos},
		Leases: leases, History: leases, Comparer: videos, Machines: newFakeMachines(), Staged: &fakeStaged{}, Events: &fakeEvents{}, EncodeArguments: []string{"-c:v", "libx265"},
		Queue: queue, Logger: slog.New(slog.DiscardHandler),
	})
	service.renewEvery = waitStep
	service.retryEvery = waitStep
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = service.Run(ctx)
	}()
	stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return service, catalog.Current().Courses[0].ID, stop
}

func waitForFinished(t *testing.T, service *Service, courseID string, want int) {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if run, _ := service.Status(courseID); run.Finished >= want {
			return
		}
	}
	run, _ := service.Status(courseID)
	t.Fatalf("run = %+v, want %d finished", run, want)
}

func waitFor(t *testing.T, service *Service, courseID string, want State) Run {
	t.Helper()
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if run, _ := service.Status(courseID); run.State == want {
			return run
		}
	}
	run, _ := service.Status(courseID)
	t.Fatalf("run = %+v, want state %s", run, want)
	return Run{}
}

func TestCompressionReplacesOnlyVerifiedSmallerEncodes(t *testing.T) {
	videos := newFakeVideos()
	service, courseID := startService(t, videos)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	run := waitFor(t, service, courseID, StateDone)

	files := videos.snapshot()
	if files[shrinks].Codec != HEVCCodec || files[drifts].Codec != h264Codec || files[grows].Codec != h264Codec || len(files) != 5 {
		t.Errorf("library after compression = %+v; want only the verified smaller encode swapped in and no leftovers", files)
	}
	if run.Total != 3 || run.Finished != 3 || run.BytesBefore != 1000 || run.BytesAfter != 400 || len(run.Skipped) != 2 {
		t.Errorf("run = %+v", run)
	}
	if len(videos.skips) != 2 {
		t.Errorf("remembered as not worth it = %+v, want the drifting and the growing video", videos.skips)
	}
}

func TestPlanLeavesOutVideosItShouldNotEncodeAndRetriesChangedOnes(t *testing.T) {
	videos := newFakeVideos()
	videos.skips[drifts] = Skip{Path: drifts, SizeBytes: 1000}
	service, courseID := startService(t, videos)

	plan, err := service.Plan(t.Context(), courseID)
	if err != nil || len(plan.Candidates) != 2 || plan.NotWorthIt != 1 || plan.AlreadyHEVC != 1 || plan.OtherCodec != 1 || plan.Unreadable != 1 {
		t.Fatalf("plan = %+v, %v; want only the two H.264 videos not yet found not worth it", plan, err)
	}
	videos.media[drifts] = Media{Codec: h264Codec, Duration: time.Minute, SizeBytes: 2000}
	if plan, _ := service.Plan(t.Context(), courseID); len(plan.Candidates) != 3 {
		t.Errorf("plan after the video changed = %+v, want it back", plan)
	}
}

func TestCancellingKeepsFinishedVideosAndDiscardsTheOneInProgress(t *testing.T) {
	videos := newFakeVideos()
	videos.blockOn = drifts
	service, courseID := startService(t, videos)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if run, _ := service.Status(courseID); run.Current != nil && run.Current.LectureTitle == "Drifts" {
			break
		}
	}
	if err := service.Cancel(t.Context(), courseID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	run := waitFor(t, service, courseID, StateCancelled)

	files := videos.snapshot()
	if files[shrinks].Codec != HEVCCodec || files[drifts].Codec != h264Codec || len(files) != 5 || run.Finished != 1 {
		t.Errorf("after cancel: library = %+v, run = %+v", files, run)
	}
}

func TestTheLibraryPageCountsWhatIsLeftFromVideosReadOnce(t *testing.T) {
	videos := newFakeVideos()
	videos.skips[drifts] = Skip{Path: drifts, SizeBytes: 1000}
	service, courseID := startService(t, videos)
	course, _ := service.deps.Catalog.Current().Course(courseID)

	before, err := service.Summarize(t.Context(), course)
	if err != nil || before.Unchecked != before.Videos || before.Pending != 0 {
		t.Fatalf("summary before any probe = %+v, %v; want every video unchecked", before, err)
	}
	if _, err := service.Plan(t.Context(), courseID); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	probesAfterPlan := videos.probes
	if _, err := service.Plan(t.Context(), courseID); err != nil || videos.probes != probesAfterPlan+1 {
		t.Errorf("planning again probed %d more videos; want only the unreadable one, since none changed", videos.probes-probesAfterPlan)
	}
	read, err := service.Summarize(t.Context(), course)
	if err != nil || read.Unchecked != 0 || read.Pending != 2 {
		t.Errorf("summary after reading = %+v, %v; want the 2 H.264 videos not found not worth it", read, err)
	}
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, service, courseID, StateDone)
	after, err := service.Summarize(t.Context(), course)
	if err != nil || after.Pending != 0 || after.Unchecked != 0 {
		t.Errorf("summary after compressing = %+v, %v; want nothing left, from the cache", after, err)
	}
}

func TestAVideoFfprobeFailedOnIsReadAgainAtTheNextPlan(t *testing.T) {
	videos := newFakeVideos()
	recovering := videos.media[shrinks]
	delete(videos.media, shrinks)
	service, courseID := startService(t, videos)
	if plan, _ := service.Plan(t.Context(), courseID); plan.Unreadable != 2 {
		t.Fatalf("plan while ffprobe fails = %+v; want the failing video unreadable", plan)
	}
	videos.mutex.Lock()
	videos.media[shrinks] = recovering
	videos.mutex.Unlock()
	if plan, _ := service.Plan(t.Context(), courseID); plan.Unreadable != 1 || len(plan.Candidates) != 3 {
		t.Errorf("plan once ffprobe recovers = %+v; want the video back among the candidates", plan)
	}
}

func TestOnlyTheChosenChaptersAreCompressed(t *testing.T) {
	videos := newFakeVideos()
	videos.media[deep] = Media{Codec: h264Codec, Duration: time.Minute, SizeBytes: 1000}
	videos.encodeAs[deep] = Media{Codec: HEVCCodec, Duration: time.Minute, SizeBytes: 400}
	service, courseID := startService(t, videos, deep)
	plan, err := service.Plan(t.Context(), courseID)
	if chapters := plan.Chapters(); err != nil || len(chapters) != 2 || chapters[1].Dir != deepChapter || chapters[1].Videos != 1 || chapters[1].TotalBytes != 1000 {
		t.Fatalf("chapters = %+v, %v; want the intro and the deep chapter with its one video", plan.Chapters(), err)
	}

	if _, err := service.Start(t.Context(), courseID, []string{deepChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	run := waitFor(t, service, courseID, StateDone)
	files := videos.snapshot()
	if run.Total != 1 || files[deep].Codec != HEVCCodec || files[shrinks].Codec != h264Codec {
		t.Errorf("run = %+v, library = %+v; want only the deep chapter encoded", run, files)
	}
}

func TestAChapterTheCourseLacksIsRefused(t *testing.T) {
	service, courseID := startService(t, newFakeVideos())
	if _, err := service.Start(t.Context(), courseID, []string{"99 - Missing"}); !errors.Is(err, ErrUnknownChapter) {
		t.Errorf("Start error = %v, want ErrUnknownChapter", err)
	}
	if _, err := service.Start(t.Context(), courseID, nil); !errors.Is(err, ErrNoChapters) {
		t.Errorf("Start error = %v, want ErrNoChapters", err)
	}
}

func TestTheEstimateLearnsFromEarlierEncodesPreferringTheSameCourse(t *testing.T) {
	videos := newFakeVideos()
	videos.savings = []Saving{{CourseDir: "other", BytesBefore: 100, BytesAfter: 90}}
	service, courseID := startService(t, videos)
	if plan, err := service.Plan(t.Context(), courseID); err != nil || plan.ShareAfter != 0.9 {
		t.Fatalf("share = %v, %v; want 0.9 from other courses", plan.ShareAfter, err)
	}

	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, service, courseID, StateDone)
	if plan, err := service.Plan(t.Context(), courseID); err != nil || plan.ShareAfter != 0.4 {
		t.Errorf("share = %v, %v; want 0.4 from this course's own encode", plan.ShareAfter, err)
	}
}

func TestAFailingSavingsStoreOnlyDropsTheEstimate(t *testing.T) {
	videos := newFakeVideos()
	videos.sumError = errors.New("database is locked")
	service, courseID := startService(t, videos)
	if plan, err := service.Plan(t.Context(), courseID); err != nil || plan.ShareAfter != 0 || len(plan.Candidates) != 3 {
		t.Errorf("plan = %+v, %v; want the candidates without an estimate", plan, err)
	}
}

func TestAVideoAnotherMachineLeasedIsLeftToItUntilItsLeaseEnds(t *testing.T) {
	videos := newFakeVideos()
	leases := newFakeLeases()
	leases.give(shrinks, "claim-1", "mac-mini")
	service, courseID := startServiceWithLeases(t, videos, leases)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if run, _ := service.Status(courseID); run.Finished == 2 {
			break
		}
	}
	if run, _ := service.Status(courseID); run.State != StateRunning || run.Finished != 2 {
		t.Fatalf("run while mac-mini holds %s = %+v; want it waiting on that video", shrinks, run)
	}
	if files := videos.snapshot(); files[shrinks].Codec != h264Codec {
		t.Errorf("the server encoded %s while mac-mini held it", shrinks)
	}

	if err := leases.Release(t.Context(), shrinks, "claim-1"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	run := waitFor(t, service, courseID, StateDone)
	if files := videos.snapshot(); files[shrinks].Codec != HEVCCodec || run.Finished != 3 || run.BytesAfter != 400 {
		t.Errorf("library = %+v, run = %+v; want the server to encode the video mac-mini let go", files[shrinks], run)
	}
}

func TestEachServerEncodeIsRecordedAndItsLeaseReleased(t *testing.T) {
	videos := newFakeVideos()
	leases := newFakeLeases()
	service, courseID := startServiceWithLeases(t, videos, leases)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, service, courseID, StateDone)

	held, history := leases.snapshot()
	if len(held) != 0 {
		t.Errorf("leases after the run = %+v; want none left", held)
	}
	if len(history) != 1 || history[0].Path != shrinks || history[0].Worker != ServerWorker ||
		history[0].BytesBefore != 1000 || history[0].BytesAfter != 400 || history[0].FinishedAt.IsZero() {
		t.Errorf("history = %+v; want the one replaced video, by the server", history)
	}
}

func TestLeasesLeftByAnEarlierRunOfTheServerAreFreedAtStart(t *testing.T) {
	videos := newFakeVideos()
	leases := newFakeLeases()
	leases.give(shrinks, serverClaim, ServerWorker)
	service, courseID := startServiceWithLeases(t, videos, leases)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, service, courseID, StateDone)

	if files := videos.snapshot(); files[shrinks].Codec != HEVCCodec {
		t.Errorf("%s = %+v; want it compressed despite the stale lease", shrinks, files[shrinks])
	}
}

func TestLosingTheLeaseStopsTheEncodeAndKeepsTheOriginal(t *testing.T) {
	videos := newFakeVideos()
	videos.blockOn = shrinks
	leases := newFakeLeases()
	service, courseID := startServiceWithLeases(t, videos, leases)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if held, _ := leases.snapshot(); held[shrinks].ClaimID == serverClaim {
			break
		}
	}
	leases.give(shrinks, "claim-1", "mac-mini")
	run := waitFor(t, service, courseID, StateDone)

	failed := slices.IndexFunc(run.Failed, func(outcome Outcome) bool { return outcome.Path == shrinks })
	if failed < 0 || run.Failed[failed].Reason != errLeaseLost.Error() {
		t.Errorf("run = %+v; want %s failed for losing its lease", run, shrinks)
	}
	if files := videos.snapshot(); files[shrinks].Codec != h264Codec || len(files) != 5 {
		t.Errorf("library = %+v; want the original kept and no leftovers", files)
	}
	if held, _ := leases.snapshot(); held[shrinks].ClaimID != "claim-1" {
		t.Errorf("leases = %+v; want mac-mini's lease kept", held)
	}
}

func TestAnEncodeAtAnotherFrameSizeIsNotKept(t *testing.T) {
	videos := newFakeVideos()
	videos.media[shrinks] = Media{Codec: h264Codec, Duration: time.Minute, SizeBytes: 1000, Width: 1920, Height: 1080}
	videos.encodeAs[shrinks] = Media{Codec: HEVCCodec, Duration: time.Minute, SizeBytes: 400, Width: 1280, Height: 720}
	service, courseID := startService(t, videos)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	run := waitFor(t, service, courseID, StateDone)

	skipped := slices.IndexFunc(run.Skipped, func(outcome Outcome) bool {
		return outcome.Path == shrinks && outcome.Reason == "encoded at 1280x720, not 1920x1080"
	})
	if files := videos.snapshot(); files[shrinks].Codec != h264Codec || skipped < 0 {
		t.Errorf("library = %+v, run = %+v; want the 720p encode refused", files[shrinks], run)
	}
}
