package transcode

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const helper = "mac-mini"

// startHelped starts both chapters with the server stuck on the first video, so a helping machine can claim the rest.
func startHelped(t *testing.T) (*Service, string, *fakeVideos, *fakeLeases) {
	t.Helper()
	videos := newFakeVideos()
	videos.media[deep] = Media{Codec: h264Codec, Duration: time.Minute, SizeBytes: 1000}
	videos.encodeAs[deep] = Media{Codec: HEVCCodec, Duration: time.Minute, SizeBytes: 400}
	videos.blockOn = shrinks
	leases := newFakeLeases()
	service, courseID := startServiceWithLeases(t, videos, leases, deep)
	if _, err := service.Start(t.Context(), courseID, []string{introChapter, deepChapter}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if held, _ := leases.snapshot(); held[shrinks].ClaimID == serverClaim {
			return service, courseID, videos, leases
		}
	}
	t.Fatal("the server never started on the first video")
	return nil, "", nil, nil
}

func claim(t *testing.T, service *Service, maxVideos int) Claim {
	t.Helper()
	claimed, ok, err := service.Claim(t.Context(), Worker{Name: helper, OS: "darwin", Cores: 10}, maxVideos)
	if err != nil || !ok {
		t.Fatalf("Claim = %+v, %v, %v; want videos", claimed, ok, err)
	}
	return claimed
}

func upload(t *testing.T, service *Service, claimed Claim, video ClaimedVideo, size int) (RemoteOutcome, error) {
	t.Helper()
	body := strings.Repeat("x", size)
	sum := sha256.Sum256([]byte(body))
	return service.AcceptResult(t.Context(), claimed.ID, video.LectureID, Upload{Body: strings.NewReader(body), SHA256: hex.EncodeToString(sum[:])})
}

func TestAMachineClaimsTheQueueChapterByChapterFromTheEnd(t *testing.T) {
	service, _, _, leases := startHelped(t)

	last := claim(t, service, 0)
	if len(last.Videos) != 1 || last.Videos[0].Chapter != deepChapter || last.Videos[0].LectureTitle != "Deep" ||
		last.Videos[0].SizeBytes != 1000 || last.Videos[0].Duration != time.Minute || last.Videos[0].LectureID == "" {
		t.Fatalf("first claim = %+v; want the deep chapter's one video", last)
	}
	if !slices.Equal(last.EncodeArguments, []string{"-c:v", "libx265"}) {
		t.Errorf("encode arguments = %v; want the server's own", last.EncodeArguments)
	}
	limited := claim(t, service, 1)
	if len(limited.Videos) != 1 || limited.Videos[0].LectureTitle != "Grows" {
		t.Fatalf("claim of one video = %+v; want the intro chapter's last", limited)
	}
	rest := claim(t, service, 0)
	if titles := lectureTitles(rest); !slices.Equal(titles, []string{"Drifts"}) {
		t.Fatalf("third claim = %v; want only what neither the server nor another claim holds", titles)
	}
	if extra, ok, err := service.Claim(t.Context(), Worker{Name: "macbook"}, 0); err != nil || ok {
		t.Errorf("claim with nothing left = %+v, %v, %v; want none", extra, ok, err)
	}
	if held, _ := leases.snapshot(); held[deep].ClaimID != last.ID || held[deep].Worker != helper || held[shrinks].ClaimID != serverClaim {
		t.Errorf("leases = %+v", held)
	}
}

func lectureTitles(claimed Claim) []string {
	titles := make([]string, len(claimed.Videos))
	for position, video := range claimed.Videos {
		titles[position] = video.LectureTitle
	}
	return titles
}

func TestTheRunWaitsForAMachinesVerifiedResultAndCountsIt(t *testing.T) {
	service, courseID, videos, leases := startHelped(t)
	claimed := claim(t, service, 0)
	close(videos.unblock)
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(waitStep) {
		if run, _ := service.Status(courseID); run.Finished == 3 {
			break
		}
	}
	if run, _ := service.Status(courseID); run.State != StateRunning {
		t.Fatalf("run before the machine's result = %+v; want it waiting", run)
	}

	outcome, err := upload(t, service, claimed, claimed.Videos[0], 400)
	if err != nil || outcome.Kind != RemoteCompressed {
		t.Fatalf("AcceptResult = %+v, %v; want it compressed", outcome, err)
	}
	run := waitFor(t, service, courseID, StateDone)
	if run.Total != 4 || run.Finished != 4 || run.BytesBefore != 2000 || run.BytesAfter != 800 {
		t.Errorf("run = %+v; want the machine's encode counted with the server's", run)
	}
	files := videos.snapshot()
	if files[deep].Codec != HEVCCodec || files[deep].SizeBytes != 400 || len(files) != 6 {
		t.Errorf("library = %+v; want the deep video replaced and no upload left behind", files)
	}
	held, history := leases.snapshot()
	machine := slices.IndexFunc(history, func(entry HistoryEntry) bool { return entry.Path == deep })
	if len(held) != 0 || machine < 0 || history[machine].Worker != helper || history[machine].SSIMMin != 0.99 {
		t.Errorf("leases = %+v, history = %+v; want the lease released and the machine recorded", held, history)
	}
	if again, err := upload(t, service, claimed, claimed.Videos[0], 400); err != nil || again != outcome {
		t.Errorf("sending the same result again = %+v, %v; want the same answer, in case it was lost", again, err)
	}
	if _, err := upload(t, service, claimed, claimed.Videos[0], 300); !errors.Is(err, ErrNotLeased) {
		t.Errorf("sending another result = %v; want ErrNotLeased", err)
	}
}

func TestADamagedUploadChangesNothingAndCanBeSentAgain(t *testing.T) {
	service, _, videos, leases := startHelped(t)
	claimed := claim(t, service, 0)
	_, err := service.AcceptResult(t.Context(), claimed.ID, claimed.Videos[0].LectureID, Upload{Body: strings.NewReader("short"), SHA256: strings.Repeat("0", 64)})
	if !errors.Is(err, ErrUploadDamaged) {
		t.Fatalf("AcceptResult with a wrong hash = %v; want ErrUploadDamaged", err)
	}
	if files := videos.snapshot(); files[deep].Codec != h264Codec || len(files) != 6 {
		t.Errorf("library = %+v; want the original and no upload left behind", files)
	}
	if held, _ := leases.snapshot(); held[deep].ClaimID != claimed.ID {
		t.Fatalf("leases = %+v; want the machine to keep the video", held)
	}
	if outcome, err := upload(t, service, claimed, claimed.Videos[0], 400); err != nil || outcome.Kind != RemoteCompressed {
		t.Errorf("sending it again = %+v, %v", outcome, err)
	}
}

func TestAnEncodeWhoseFramesDifferIsEncodedAgainByTheServer(t *testing.T) {
	service, courseID, videos, leases := startHelped(t)
	videos.mutex.Lock()
	videos.ssim[3] = 0.6
	videos.mutex.Unlock()
	claimed := claim(t, service, 0)

	outcome, err := upload(t, service, claimed, claimed.Videos[0], 400)
	if err != nil || outcome.Kind != RemoteFailed || !strings.Contains(outcome.Reason, "lowest 0.600") {
		t.Fatalf("AcceptResult = %+v, %v; want it refused for the frame that differs", outcome, err)
	}
	if files := videos.snapshot(); files[deep].Codec != h264Codec {
		t.Fatalf("%s = %+v; want the original kept", deep, files[deep])
	}
	again, ok, _ := service.Claim(t.Context(), Worker{Name: "macbook"}, 0)
	if ok && slices.Contains(lectureTitles(again), "Deep") {
		t.Errorf("claim after the failure = %v; want the video left to the server", lectureTitles(again))
	}
	if err := service.ReleaseClaim(t.Context(), again.ID); err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}

	close(videos.unblock)
	run := waitFor(t, service, courseID, StateDone)
	_, history := leases.snapshot()
	server := slices.IndexFunc(history, func(entry HistoryEntry) bool { return entry.Path == deep && entry.Worker == ServerWorker })
	if files := videos.snapshot(); files[deep].Codec != HEVCCodec || server < 0 || len(run.Failed) != 0 {
		t.Errorf("library = %+v, history = %+v, run = %+v; want the server to encode it instead", files[deep], history, run)
	}
}

func TestAnUploadNoSmallerThanTheOriginalIsNotWorthIt(t *testing.T) {
	service, courseID, videos, _ := startHelped(t)
	claimed := claim(t, service, 0)

	outcome, err := upload(t, service, claimed, claimed.Videos[0], 1000)
	if err != nil || outcome.Kind != RemoteNotWorthIt {
		t.Fatalf("AcceptResult = %+v, %v; want not worth it", outcome, err)
	}
	videos.mutex.Lock()
	skip := videos.skips[deep]
	videos.mutex.Unlock()
	if skip.SizeBytes != 1000 {
		t.Errorf("skips = %+v; want the video remembered as not worth it", skip)
	}
	close(videos.unblock)
	run := waitFor(t, service, courseID, StateDone)
	if !slices.ContainsFunc(run.Skipped, func(outcome Outcome) bool { return outcome.Path == deep }) {
		t.Errorf("run = %+v; want the video counted as skipped", run)
	}
}

func TestAVideoGivenBackIsEncodedByTheServer(t *testing.T) {
	service, courseID, videos, _ := startHelped(t)
	claimed := claim(t, service, 0)
	if err := service.Heartbeat(t.Context(), claimed.ID, nil); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if err := service.ReportFailure(t.Context(), "another-claim", claimed.Videos[0].LectureID, "ffmpeg crashed"); !errors.Is(err, ErrNotLeased) {
		t.Errorf("ReportFailure by a claim not holding it = %v; want ErrNotLeased", err)
	}
	if err := service.ReportFailure(t.Context(), claimed.ID, claimed.Videos[0].LectureID, "ffmpeg crashed"); err != nil {
		t.Fatalf("ReportFailure: %v", err)
	}
	if err := service.Heartbeat(t.Context(), claimed.ID, nil); !errors.Is(err, ErrClaimGone) {
		t.Errorf("Heartbeat with nothing held = %v; want ErrClaimGone", err)
	}

	close(videos.unblock)
	waitFor(t, service, courseID, StateDone)
	if files := videos.snapshot(); files[deep].Codec != HEVCCodec {
		t.Errorf("%s = %+v; want the server to encode it", deep, files[deep])
	}
}

func TestTheSourceIsServedOnlyToTheClaimHoldingIt(t *testing.T) {
	service, _, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	if path, err := service.SourcePath(t.Context(), claimed.ID, claimed.Videos[0].LectureID); err != nil || path != deep {
		t.Errorf("SourcePath = %q, %v; want %s", path, err, deep)
	}
	if _, err := service.SourcePath(t.Context(), "another-claim", claimed.Videos[0].LectureID); !errors.Is(err, ErrNotLeased) {
		t.Errorf("SourcePath for another claim = %v; want ErrNotLeased", err)
	}
	if _, err := service.SourcePath(t.Context(), claimed.ID, "no-such-lecture"); !errors.Is(err, ErrVideoNotFound) {
		t.Errorf("SourcePath of an unknown lecture = %v; want ErrVideoNotFound", err)
	}
	if err := service.ReleaseClaim(t.Context(), claimed.ID); err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	if _, err := service.SourcePath(t.Context(), claimed.ID, claimed.Videos[0].LectureID); !errors.Is(err, ErrNotLeased) {
		t.Errorf("SourcePath after ReleaseClaim = %v; want ErrNotLeased", err)
	}
}

func TestOnlyTheLatestWorkerTokenLetsAMachineIn(t *testing.T) {
	service, _ := startService(t, newFakeVideos())
	if enabled, _, err := service.CheckWorkerToken(t.Context(), "anything"); err != nil || enabled {
		t.Fatalf("CheckWorkerToken before any token = %v, %v; want machines not enabled", enabled, err)
	}
	first, err := service.NewWorkerToken(t.Context())
	if err != nil {
		t.Fatalf("NewWorkerToken: %v", err)
	}
	second, _ := service.NewWorkerToken(t.Context())
	for token, want := range map[string]bool{first: false, second: true, "": false} {
		if enabled, valid, err := service.CheckWorkerToken(t.Context(), token); err != nil || !enabled || valid != want {
			t.Errorf("CheckWorkerToken(%q) = %v, %v, %v; want valid %v", token, enabled, valid, err, want)
		}
	}
}

func TestComparedFramesAreSpreadOverTheVideo(t *testing.T) {
	moments := sampleMoments(10 * time.Minute)
	if len(moments) != ssimSamples || !slices.IsSorted(moments) || moments[0] < 0 || moments[len(moments)-1] >= 10*time.Minute-ssimEndMargin {
		t.Errorf("moments = %v; want %d in order, inside the video", moments, ssimSamples)
	}
	if short := sampleMoments(500 * time.Millisecond); !slices.Equal(short, []time.Duration{0}) {
		t.Errorf("moments of a half-second video = %v; want its first frame", short)
	}
}

func TestAnEncodeArrivesInPartsAndAPartMayBeSentTwice(t *testing.T) {
	service, _, videos, _ := startHelped(t)
	claimed := claim(t, service, 0)
	body := strings.Repeat("abcd", 100)
	sum := sha256.Sum256([]byte(body))
	send := func(from, to int) (RemoteOutcome, error) {
		return service.AcceptResult(t.Context(), claimed.ID, claimed.Videos[0].LectureID, Upload{
			Body: strings.NewReader(body[from:to]), SHA256: hex.EncodeToString(sum[:]), Offset: int64(from), Total: int64(len(body)),
		})
	}
	if _, err := send(150, 300); !errors.Is(err, ErrUploadOutOfOrder) {
		t.Fatalf("a later part first = %v; want ErrUploadOutOfOrder", err)
	}
	for _, part := range [][2]int{{0, 150}, {150, 300}, {150, 300}} {
		if outcome, err := send(part[0], part[1]); err != nil || outcome.Kind != RemoteIncomplete {
			t.Fatalf("part %v = %+v, %v; want more parts awaited", part, outcome, err)
		}
	}
	if files := videos.snapshot(); files[deep].Codec != h264Codec {
		t.Fatalf("%s = %+v; want the original until the last part", deep, files[deep])
	}
	if outcome, err := send(300, 400); err != nil || outcome.Kind != RemoteCompressed {
		t.Fatalf("last part = %+v, %v; want it compressed", outcome, err)
	}
	if files := videos.snapshot(); files[deep].Codec != HEVCCodec || files[deep].SizeBytes != 400 || len(files) != 6 {
		t.Errorf("library = %+v; want the video replaced and no part left behind", files)
	}
}

func TestAPartCutShortIsSentAgainFromWhereItStarted(t *testing.T) {
	service, _, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	body := strings.Repeat("abcd", 100)
	sum := sha256.Sum256([]byte(body))
	send := func(from int, reader io.Reader) (RemoteOutcome, error) {
		return service.AcceptResult(t.Context(), claimed.ID, claimed.Videos[0].LectureID, Upload{
			Body: reader, SHA256: hex.EncodeToString(sum[:]), Offset: int64(from), Total: int64(len(body)),
		})
	}
	if _, err := send(0, strings.NewReader(body[:200])); err != nil {
		t.Fatalf("first part: %v", err)
	}
	if _, err := send(200, io.MultiReader(strings.NewReader(body[200:250]), iotest.ErrReader(io.ErrUnexpectedEOF))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("cut part = %v; want the read error", err)
	}
	if outcome, err := send(200, strings.NewReader(body[200:])); err != nil || outcome.Kind != RemoteCompressed {
		t.Errorf("the part again = %+v, %v; want it compressed", outcome, err)
	}
}
