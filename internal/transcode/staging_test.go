package transcode

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeStaged struct {
	mutex  sync.Mutex
	staged []Staged
}

func (store *fakeStaged) find(matches func(Staged) bool) (Staged, bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	index := slices.IndexFunc(store.staged, matches)
	if index < 0 {
		return Staged{}, false, nil
	}
	return store.staged[index], true, nil
}

func (store *fakeStaged) Save(_ context.Context, staged Staged) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.staged = append(store.staged, staged)
	return nil
}

func (store *fakeStaged) List(context.Context) ([]Staged, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return slices.Clone(store.staged), nil
}

func (store *fakeStaged) Find(_ context.Context, id string) (Staged, bool, error) {
	return store.find(func(staged Staged) bool { return staged.ID == id })
}

func (store *fakeStaged) FindOf(_ context.Context, videoPath string) (Staged, bool, error) {
	return store.find(func(staged Staged) bool { return staged.Path == videoPath })
}

func (store *fakeStaged) Delete(_ context.Context, id string) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.staged = slices.DeleteFunc(store.staged, func(staged Staged) bool { return staged.ID == id })
	return nil
}

// startStaged has a machine that does not merge automatically send its encode of the deep video.
func startStaged(t *testing.T) (*Service, string, *fakeVideos, *fakeLeases, StagedVideo) {
	t.Helper()
	service, courseID, videos, leases := startHelped(t)
	machine, _ := connect(t, service, helper)
	if err := service.SetMachineMerging(t.Context(), machine.ID, false); err != nil {
		t.Fatalf("SetMachineMerging: %v", err)
	}
	claimed, ok, err := service.Claim(t.Context(), machine, 1)
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if outcome, err := upload(t, service, claimed, claimed.Videos[0], 400); err != nil || outcome.Kind != RemoteStaged {
		t.Fatalf("AcceptResult = %+v, %v; want it staged", outcome, err)
	}
	waiting, err := service.StagedVideos(t.Context())
	if err != nil || len(waiting) != 1 {
		t.Fatalf("StagedVideos = %+v, %v; want one", waiting, err)
	}
	return service, courseID, videos, leases, waiting[0]
}

func TestAStagedEncodeLeavesTheOriginalUntilItIsMerged(t *testing.T) {
	service, courseID, videos, leases, waiting := startStaged(t)
	if waiting.Path != deep || waiting.Worker != helper || waiting.LectureTitle != "Deep" || waiting.CourseID != courseID ||
		waiting.SourceSize != 1000 || waiting.BytesAfter != 400 || waiting.Problem != "" || !strings.HasPrefix(waiting.StagedPath, stagingDir+"/") {
		t.Errorf("staged = %+v", waiting)
	}
	if media := videos.snapshot()[deep]; media.Codec != H264Codec {
		t.Errorf("original while its encode waits = %+v; want it untouched", media)
	}
	if run, _ := service.Status(courseID); run.Finished != 1 || run.Staged != 1 || run.BytesBefore != 0 {
		t.Errorf("run = %+v; want one finished and waiting, nothing saved yet", run)
	}
	if plan, err := service.Plan(t.Context(), courseID); err != nil || plan.Staged != 1 || slices.ContainsFunc(plan.Candidates, func(candidate Candidate) bool { return candidate.Path == deep }) {
		t.Errorf("plan = %+v, %v; want the staged video not encoded again", plan, err)
	}

	course, _ := service.deps.Catalog.Current().Course(courseID)
	if summary, err := service.Summarize(t.Context(), course); err != nil || summary.Staged != 1 {
		t.Errorf("summary = %+v, %v; want one waiting", summary, err)
	}

	if failures := service.Merge(t.Context(), []string{waiting.ID, "gone"}); len(failures) != 1 || failures[0].ID != "gone" {
		t.Errorf("Merge failures = %+v; want only the unknown one", failures)
	}
	if media := videos.snapshot()[deep]; media.Codec != HEVCCodec || media.SizeBytes != 400 {
		t.Errorf("original after merging = %+v; want the encode", media)
	}
	if run, _ := service.Status(courseID); run.Finished != 1 || run.Staged != 0 || run.BytesBefore != 1000 || run.BytesAfter != 400 {
		t.Errorf("run after merging = %+v; want the saving counted", run)
	}
	if _, history := leases.snapshot(); len(history) != 1 || history[0].Worker != helper || history[0].SSIMMin == 0 {
		t.Errorf("history = %+v; want the machine's encode", history)
	}
	if left, err := service.StagedVideos(t.Context()); err != nil || len(left) != 0 {
		t.Errorf("StagedVideos after merging = %+v, %v", left, err)
	}
}

func TestADiscardedEncodeIsMadeAgainByTheServer(t *testing.T) {
	service, courseID, videos, _, waiting := startStaged(t)
	if failures := service.Discard(t.Context(), []string{waiting.ID}); len(failures) != 0 {
		t.Fatalf("Discard failures = %+v", failures)
	}
	files := videos.snapshot()
	if _, ok := files[waiting.StagedPath]; ok || files[deep].Codec != H264Codec {
		t.Errorf("files = %+v; want the encode gone and the original kept", files)
	}
	if run, _ := service.Status(courseID); run.Finished != 0 || run.Staged != 0 {
		t.Errorf("run = %+v; want the video taken out of it", run)
	}
	claimed, ok, err := service.Claim(t.Context(), connected(t, service, "macbook"), 0)
	if err != nil || (ok && slices.Contains(lectureTitles(claimed), "Deep")) {
		t.Errorf("Claim = %+v, %v; want the discarded video left to the server", claimed, err)
	}
	if err := service.ReleaseClaim(t.Context(), claimed.ID); err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	close(videos.unblock)
	if run := waitFor(t, service, courseID, StateDone); run.Finished != run.Total || run.Staged != 0 {
		t.Errorf("run = %+v; want every video finished", run)
	}
	if media := videos.snapshot()[deep]; media.Codec != HEVCCodec {
		t.Errorf("discarded video at the end = %+v; want the server's encode", media)
	}
}

func TestAnEncodeOfAChangedOriginalIsNeverMerged(t *testing.T) {
	service, courseID, videos, _, waiting := startStaged(t)
	videos.mutex.Lock()
	videos.media[deep] = Media{Codec: H264Codec, Duration: time.Minute, SizeBytes: 2000}
	videos.mutex.Unlock()
	if failures := service.Merge(t.Context(), []string{waiting.ID}); len(failures) != 1 || failures[0].Reason != errSourceChanged.Error() {
		t.Errorf("Merge failures = %+v; want the changed original refused", failures)
	}
	if media := videos.snapshot()[deep]; media.SizeBytes != 2000 {
		t.Errorf("original = %+v; want it untouched", media)
	}
	if listed, err := service.StagedVideos(t.Context()); err != nil || len(listed) != 1 || listed[0].Problem == "" {
		t.Errorf("StagedVideos = %+v, %v; want the problem shown", listed, err)
	}
	if plan, err := service.Plan(t.Context(), courseID); err != nil || plan.Staged != 0 {
		t.Errorf("plan = %+v, %v; want the new original encoded", plan, err)
	}
}

func TestStagedEncodesOutliveTheirMachine(t *testing.T) {
	service, _, _, _, waiting := startStaged(t)
	machine, _, err := service.deps.Machines.FindByName(t.Context(), helper)
	if err != nil {
		t.Fatalf("FindByName: %v", err)
	}
	if err := service.RemoveMachine(t.Context(), machine.ID); err != nil {
		t.Fatalf("RemoveMachine: %v", err)
	}
	if failures := service.Merge(t.Context(), []string{waiting.ID}); len(failures) != 0 {
		t.Errorf("Merge after the machine was removed = %+v; want it merged", failures)
	}
}

func TestAVideoStagedWhileItsCourseWasPlannedIsNotEncodedAgain(t *testing.T) {
	service, courseID, videos, _, waiting := startStaged(t)
	service.mutex.Lock()
	work := service.work[courseID]
	delete(work.settled, deep)
	candidate := work.plan.Candidates[slices.IndexFunc(work.plan.Candidates, func(candidate Candidate) bool { return candidate.Path == deep })]
	service.mutex.Unlock()
	if !service.compressUnlessElsewhere(t.Context(), courseID, candidate) || !service.isSettled(courseID, deep) {
		t.Fatal("the staged video was not settled")
	}
	if media := videos.snapshot()[deep]; media.Codec != H264Codec {
		t.Errorf("original = %+v; want it left waiting", media)
	}
	if failures := service.Merge(t.Context(), []string{waiting.ID}); len(failures) != 0 {
		t.Errorf("Merge failures = %+v", failures)
	}
}
