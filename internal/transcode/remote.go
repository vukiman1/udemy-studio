package transcode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"slices"
	"strings"
	"time"
)

const (
	// A claim is one chapter at most, and small enough that a machine that vanishes loses little work.
	claimMaxVideos = 15
	claimMaxBytes  = 2 << 30
	// HeartbeatEvery is how often a helping machine renews its claim, well inside the lease.
	HeartbeatEvery = leaseDuration / 6
	remoteSuffix   = ".h265.remote.tmp"
	// Frames compared with the original before another machine's encode replaces it.
	ssimSamples = 10
	// Stay clear of the last second, where an encode may end a frame early.
	ssimEndMargin = time.Second
	// The comparison catches a broken encode, not a weaker one: the machine encodes with this server's options, and
	// how high a good encode scores depends on the lecture. Measured 2026-12-23 on 0.2 s windows: good encodes
	// scored a mean of 0.97 (camera) to 0.999 (slides), lowest 0.91; corrupt or half-blacked encodes a mean of
	// 0.68–0.77, lowest 0.49–0.70; yet CRF 40 slides still scored 0.996.
	minMeanSSIM = 0.90
	minSSIM     = 0.80
)

var (
	ErrVideoNotFound = errors.New("no such video")
	ErrNotLeased     = errors.New("the video is not leased to this claim; the lease may have expired")
	ErrClaimGone     = errors.New("the claim holds no video any more; its leases expired or were released")
	ErrUploadDamaged = errors.New("the upload does not match its SHA-256; send it again")
)

// Comparer scores frames of an encode against the original's, both relative to the library.
type Comparer interface {
	CompareFrames(ctx context.Context, original, encoded string, at []time.Duration) ([]float64, error)
}

// TokenStore keeps the SHA-256 of the token helping machines present.
type TokenStore interface {
	WorkerTokenHash(ctx context.Context) (string, bool, error)
	SaveWorkerTokenHash(ctx context.Context, hash string) error
}

// Worker describes a machine helping with encoding.
type Worker struct {
	Name  string
	OS    string
	Cores int
}

type ClaimedVideo struct {
	LectureID    string
	Chapter      string
	LectureTitle string
	SizeBytes    int64
	Duration     time.Duration
}

// Claim is the videos one machine leased in one request, from one chapter.
type Claim struct {
	ID     string
	Videos []ClaimedVideo
	// EncodeArguments are the ffmpeg output options to encode with.
	EncodeArguments []string
}

type RemoteOutcomeKind string

const (
	RemoteCompressed RemoteOutcomeKind = "compressed"
	RemoteNotWorthIt RemoteOutcomeKind = "notWorthIt"
	RemoteFailed     RemoteOutcomeKind = "failed"
)

type RemoteOutcome struct {
	Kind   RemoteOutcomeKind
	Reason string
}

// Claim leases a machine the last chapter of the queue that still has videos nobody holds, so it works
// from the end while this server works from the start. It reports false when nothing is left.
func (service *Service) Claim(ctx context.Context, worker Worker, maxVideos int) (Claim, bool, error) {
	if maxVideos <= 0 || maxVideos > claimMaxVideos {
		maxVideos = claimMaxVideos
	}
	claim := Claim{ID: rand.Text(), EncodeArguments: slices.Clone(service.deps.EncodeArguments)}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	courses := slices.Clone(service.queue)
	if service.running != "" {
		courses = slices.Insert(courses, 0, service.running)
	}
	for _, courseID := range slices.Backward(courses) {
		work := service.work[courseID]
		chapters := byChapter(work.plan.Candidates)
		for _, chapter := range slices.Backward(chapters) {
			taken, err := service.leaseFromEnd(ctx, claim.ID, worker.Name, work, chapter, maxVideos)
			if err != nil {
				return Claim{}, false, errors.Join(err, service.deps.Leases.ReleaseClaim(context.WithoutCancel(ctx), claim.ID))
			}
			if len(taken) == 0 {
				continue
			}
			for _, candidate := range taken {
				claim.Videos = append(claim.Videos, ClaimedVideo{
					LectureID: candidate.LectureID, Chapter: chapterOf(candidate.Path), LectureTitle: candidate.LectureTitle,
					SizeBytes: candidate.Media.SizeBytes, Duration: candidate.Media.Duration,
				})
			}
			service.sawWorker(worker, courseID, claim)
			service.deps.Logger.Info("videos leased to another machine", "worker", worker.Name, "claim", claim.ID, "chapter", chapterOf(taken[0].Path), "videos", len(taken))
			return claim, true, nil
		}
	}
	service.sawWorker(worker, "", Claim{})
	return Claim{}, false, nil
}

func byChapter(candidates []Candidate) [][]Candidate {
	var chapters [][]Candidate
	for position, candidate := range candidates {
		if position == 0 || chapterOf(candidates[position-1].Path) != chapterOf(candidate.Path) {
			chapters = append(chapters, nil)
		}
		chapters[len(chapters)-1] = append(chapters[len(chapters)-1], candidate)
	}
	return chapters
}

// leaseFromEnd leases the last videos of a chapter nobody holds, up to the claim's limits, in chapter order.
func (service *Service) leaseFromEnd(ctx context.Context, claimID, workerName string, work *courseWork, chapter []Candidate, maxVideos int) ([]Candidate, error) {
	var taken []Candidate
	var takenBytes int64
	now := service.now()
	for _, candidate := range slices.Backward(chapter) {
		if len(taken) == maxVideos || (len(taken) > 0 && takenBytes+candidate.Media.SizeBytes > claimMaxBytes) {
			break
		}
		if work.settled[candidate.Path] || work.serverOnly[candidate.Path] || candidate.LectureID == "" {
			continue
		}
		info, err := service.deps.Files.Stat(candidate.Path)
		// A video changed since it was planned is left to this server, which plans it again.
		if err != nil || info.Size() != candidate.Media.SizeBytes {
			continue
		}
		lease := Lease{
			Path: candidate.Path, ClaimID: claimID, Worker: workerName,
			SourceSize: info.Size(), SourceModTime: info.ModTime(), ExpiresAt: now.Add(leaseDuration),
		}
		_, acquired, err := service.deps.Leases.Acquire(ctx, lease, now)
		if err != nil {
			return nil, fmt.Errorf("lease %s: %w", candidate.Path, err)
		}
		if acquired {
			taken = append(taken, candidate)
			takenBytes += candidate.Media.SizeBytes
		}
	}
	slices.Reverse(taken)
	return taken, nil
}

// Heartbeat keeps a machine's claim on its videos for another lease period and notes how far it is.
func (service *Service) Heartbeat(ctx context.Context, claimID string, progress []VideoProgress) error {
	now := service.now()
	held, err := service.deps.Leases.RenewClaim(ctx, claimID, now.Add(leaseDuration), now)
	if err != nil {
		return err
	}
	if held == 0 {
		return ErrClaimGone
	}
	service.noteProgress(claimID, progress)
	return nil
}

// SourcePath is the library path of a video the claim holds, for the machine to download.
func (service *Service) SourcePath(ctx context.Context, claimID, lectureID string) (string, error) {
	path, _, err := service.leasedVideo(ctx, claimID, lectureID)
	return path, err
}

func (service *Service) leasedVideo(ctx context.Context, claimID, lectureID string) (string, Lease, error) {
	lecture, ok := service.deps.Catalog.Current().Lecture(lectureID)
	if !ok || lecture.VideoPath == "" {
		return "", Lease{}, fmt.Errorf("%w: %s", ErrVideoNotFound, lectureID)
	}
	lease, found, err := service.deps.Leases.Find(ctx, lecture.VideoPath)
	if err != nil {
		return "", Lease{}, err
	}
	if !found || lease.ClaimID != claimID || !lease.ExpiresAt.After(service.now()) {
		return "", Lease{}, ErrNotLeased
	}
	return lecture.VideoPath, lease, nil
}

// ReleaseClaim gives back every video of a claim not yet sent, as when the machine stops.
func (service *Service) ReleaseClaim(ctx context.Context, claimID string) error {
	if err := service.deps.Leases.ReleaseClaim(ctx, claimID); err != nil {
		return err
	}
	service.updateWorker(claimID, func(status *WorkerStatus) { status.Videos = nil })
	service.signalRemote()
	return nil
}

// ReportFailure takes back a video a machine could not encode; this server then encodes it itself.
func (service *Service) ReportFailure(ctx context.Context, claimID, lectureID, reason string) error {
	path, _, err := service.leasedVideo(ctx, claimID, lectureID)
	if err != nil {
		return err
	}
	service.deps.Logger.Warn("another machine could not encode a video; encoding it here", "path", path, "claim", claimID, "reason", reason)
	service.noteVideoDone(claimID, lectureID, false)
	service.giveBack(ctx, path, claimID)
	return nil
}

// giveBack releases a machine's lease and leaves the video to this server.
func (service *Service) giveBack(ctx context.Context, path, claimID string) {
	service.mutex.Lock()
	if courseID, ok := service.courseOf(path); ok {
		service.work[courseID].serverOnly[path] = true
	}
	service.mutex.Unlock()
	service.releaseRemote(ctx, path, claimID)
}

func (service *Service) releaseRemote(ctx context.Context, path, claimID string) {
	if err := service.deps.Leases.Release(context.WithoutCancel(ctx), path, claimID); err != nil {
		service.deps.Logger.Warn("lease left to expire", "path", path, "err", err)
	}
	service.signalRemote()
}

// courseOf finds the queued or running course a video belongs to; the caller holds the mutex.
func (service *Service) courseOf(path string) (string, bool) {
	for courseID, work := range service.work {
		if slices.ContainsFunc(work.plan.Candidates, func(candidate Candidate) bool { return candidate.Path == path }) {
			return courseID, true
		}
	}
	return "", false
}

func (service *Service) candidateOf(path string, original Media) (string, Candidate) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	courseID, ok := service.courseOf(path)
	if !ok {
		return "", Candidate{Path: path, Media: original}
	}
	index := slices.IndexFunc(service.work[courseID].plan.Candidates, func(candidate Candidate) bool { return candidate.Path == path })
	return courseID, service.work[courseID].plan.Candidates[index]
}

func (service *Service) signalRemote() {
	select {
	case service.remoteDone <- struct{}{}:
	default:
	}
}

// AcceptResult receives a machine's encode of a video it holds and replaces the original only once the encode
// is verified: same codec, length and frame size, smaller, the original unchanged meanwhile, and frames that
// look like the original's. The upload goes to a hidden file next to the original, so a bad one changes nothing.
func (service *Service) AcceptResult(ctx context.Context, claimID, lectureID string, body io.Reader, sha256Hex string) (RemoteOutcome, error) {
	path, lease, err := service.leasedVideo(ctx, claimID, lectureID)
	if err != nil {
		return RemoteOutcome{}, err
	}
	original, err := service.probe(ctx, path)
	if err != nil {
		return RemoteOutcome{}, fmt.Errorf("read the original %s: %w", path, err)
	}
	temporary := hiddenSibling(path, remoteSuffix)
	defer service.discard(temporary)
	written, sum, err := service.receive(temporary, body, original.SizeBytes)
	if err != nil {
		return RemoteOutcome{}, err
	}
	if written < original.SizeBytes && !strings.EqualFold(sum, sha256Hex) {
		return RemoteOutcome{}, ErrUploadDamaged
	}
	// The upload is in, so the client hanging up from here on must not leave the check half done.
	checkCtx := context.WithoutCancel(ctx)
	courseID, candidate := service.candidateOf(path, original)
	var outcome RemoteOutcome
	var ssimMin float64
	if written >= original.SizeBytes {
		outcome = RemoteOutcome{Kind: RemoteNotWorthIt, Reason: notSmallerReason(written, original.SizeBytes)}
	} else {
		var encoded Media
		outcome, encoded, ssimMin = service.checkRemote(checkCtx, lease, path, original, temporary)
		if outcome.Kind == RemoteCompressed {
			outcome = service.replace(checkCtx, lease, path, temporary, original, encoded, ssimMin)
		}
	}
	service.deps.Logger.Info("another machine's encode received", "path", path, "worker", lease.Worker, "outcome", outcome.Kind, "reason", outcome.Reason, "ssim_min", ssimMin)
	service.noteVideoDone(claimID, lectureID, outcome.Kind != RemoteFailed)
	switch outcome.Kind {
	case RemoteCompressed:
		size := service.sizeAfter(path)
		service.settle(courseID, candidate, fileResult{kind: fileCompressed, bytesAfter: size})
	case RemoteNotWorthIt:
		service.remember(checkCtx, Skip{Path: path, SizeBytes: original.SizeBytes, Reason: outcome.Reason})
		service.settle(courseID, candidate, fileResult{kind: fileNotWorthIt, reason: outcome.Reason})
	case RemoteFailed:
		service.giveBack(checkCtx, path, claimID)
		return outcome, nil
	}
	service.releaseRemote(checkCtx, path, claimID)
	return outcome, nil
}

// receive writes an upload to a temporary file, stopping once it is as large as the original, since it could
// then never be kept. It returns how much it wrote and the SHA-256 of what it wrote.
func (service *Service) receive(temporary string, body io.Reader, limit int64) (int64, string, error) {
	file, err := service.deps.Files.Create(temporary)
	if err != nil {
		return 0, "", fmt.Errorf("create %s: %w", temporary, err)
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, limit))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return 0, "", fmt.Errorf("receive the encode: %w", err)
	}
	return written, hex.EncodeToString(hash.Sum(nil)), nil
}

func (service *Service) checkRemote(ctx context.Context, lease Lease, path string, original Media, temporary string) (RemoteOutcome, Media, float64) {
	encoded, err := service.deps.Prober.Probe(ctx, temporary)
	if err != nil {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("probe the encoded file: %v", err)}, Media{}, 0
	}
	switch reason, verdict := judgeEncode(original, encoded); verdict {
	case encodeDiffers:
		return RemoteOutcome{Kind: RemoteFailed, Reason: reason}, Media{}, 0
	case encodeNotSmaller:
		return RemoteOutcome{Kind: RemoteNotWorthIt, Reason: reason}, Media{}, 0
	case encodeKept:
	}
	if reason, changed := service.changedSince(lease, path); changed {
		return RemoteOutcome{Kind: RemoteFailed, Reason: reason}, Media{}, 0
	}
	scores, err := service.deps.Comparer.CompareFrames(ctx, path, temporary, sampleMoments(original.Duration))
	if err != nil || len(scores) == 0 {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("compare frames with the original: %v", err)}, Media{}, 0
	}
	mean, lowest := meanAndMin(scores)
	if mean < minMeanSSIM || lowest < minSSIM {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("frames differ from the original: SSIM mean %.3f, lowest %.3f", mean, lowest)}, Media{}, lowest
	}
	return RemoteOutcome{Kind: RemoteCompressed}, encoded, lowest
}

func (service *Service) changedSince(lease Lease, path string) (string, bool) {
	info, err := service.deps.Files.Stat(path)
	if err != nil {
		return fmt.Sprintf("read the original: %v", err), true
	}
	if info.Size() != lease.SourceSize || !info.ModTime().Equal(lease.SourceModTime) {
		return "the original changed while it was being encoded", true
	}
	return "", false
}

// replace swaps a verified encode in, provided the machine still holds the lease, so a lease that expired
// meanwhile and went to this server never has two encodes land on the same video.
func (service *Service) replace(ctx context.Context, lease Lease, path, temporary string, original, encoded Media, ssimMin float64) RemoteOutcome {
	now := service.now()
	held, err := service.deps.Leases.Renew(ctx, path, lease.ClaimID, now.Add(leaseDuration), now)
	if err != nil || !held {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("%v (%v)", ErrNotLeased, err)}
	}
	if err := service.deps.Files.Rename(temporary, path); err != nil {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("replace the original: %v", err)}
	}
	service.recordSaving(ctx, path, original.SizeBytes, encoded.SizeBytes)
	service.recordHistory(ctx, HistoryEntry{
		Path: path, Worker: lease.Worker, FinishedAt: service.now(),
		BytesBefore: original.SizeBytes, BytesAfter: encoded.SizeBytes, SSIMMin: ssimMin,
	})
	if info, err := service.deps.Files.Stat(path); err == nil {
		service.cache.store(path, info, encoded, nil)
	}
	return RemoteOutcome{Kind: RemoteCompressed}
}

func (service *Service) sizeAfter(path string) int64 {
	info, err := service.deps.Files.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// sampleMoments spreads the compared frames over the video, each at a random point of its stretch,
// so an encode cannot be good only at predictable moments.
func sampleMoments(length time.Duration) []time.Duration {
	usable := length - ssimEndMargin
	if usable <= 0 {
		return []time.Duration{0}
	}
	stretch := usable / ssimSamples
	moments := make([]time.Duration, 0, ssimSamples)
	for index := range ssimSamples {
		moment := stretch * time.Duration(index)
		if stretch > 0 {
			moment += time.Duration(mathrand.Int64N(int64(stretch))) //nolint:gosec // reason: spreading samples needs no unpredictability against an attacker
		}
		moments = append(moments, moment)
	}
	return moments
}

func meanAndMin(scores []float64) (float64, float64) {
	var sum float64
	for _, score := range scores {
		sum += score
	}
	return sum / float64(len(scores)), slices.Min(scores)
}

// NewWorkerToken makes the token helping machines present, replacing any earlier one; only its hash is kept.
func (service *Service) NewWorkerToken(ctx context.Context) (string, error) {
	token := rand.Text()
	if err := service.deps.Tokens.SaveWorkerTokenHash(ctx, tokenHash(token)); err != nil {
		return "", err
	}
	return token, nil
}

// CheckWorkerToken reports whether helping machines are enabled at all, by a token having been made, and whether this one is it.
func (service *Service) CheckWorkerToken(ctx context.Context, token string) (enabled, valid bool, err error) {
	hash, found, err := service.deps.Tokens.WorkerTokenHash(ctx)
	if err != nil || !found {
		return false, false, err
	}
	return true, subtle.ConstantTimeCompare([]byte(tokenHash(token)), []byte(hash)) == 1, nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
