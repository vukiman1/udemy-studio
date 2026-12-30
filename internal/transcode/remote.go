package transcode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	mathrand "math/rand/v2"
	"slices"
	"strings"
	"sync"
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
	ErrVideoNotFound    = errors.New("no such video")
	ErrNotLeased        = errors.New("the video is not leased to this claim; the lease may have expired")
	ErrClaimGone        = errors.New("the claim holds no video any more; its leases expired or were released")
	ErrUploadOutOfOrder = errors.New("this part does not follow what the server has; send the encode again from its start")
	ErrUploadDamaged    = errors.New("the upload does not match its SHA-256; send it again")
)

// Comparer scores frames of an encode against the original's, both relative to the library.
type Comparer interface {
	CompareFrames(ctx context.Context, original, encoded string, at []time.Duration) ([]float64, error)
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
	// RemoteStaged is a verified encode waiting to be merged.
	RemoteStaged     RemoteOutcomeKind = "staged"
	RemoteNotWorthIt RemoteOutcomeKind = "notWorthIt"
	RemoteFailed     RemoteOutcomeKind = "failed"
	// RemoteIncomplete means more parts of the encode are to come.
	RemoteIncomplete RemoteOutcomeKind = "incomplete"
)

type RemoteOutcome struct {
	Kind   RemoteOutcomeKind
	Reason string
}

// Claim leases a machine the last chapter of the queue that still has videos nobody holds, so it works
// from the end while this server works from the start. It reports false when nothing is left. The machine is the one
// Authenticate found, and reportedName what it calls itself, which counts only when the shared token was presented.
func (service *Service) Claim(ctx context.Context, machine Machine, reportedName string, maxVideos int) (Claim, bool, error) {
	if machine.ID == "" {
		var err error
		if machine, err = service.machineNamed(ctx, reportedName); err != nil {
			return Claim{}, false, err
		}
	}
	service.sawMachine(ctx, machine.Name)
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
			taken, err := service.leaseFromEnd(ctx, claim.ID, machine.Name, work, chapter, maxVideos)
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
			service.claims[machine.Name] = &machineClaim{id: claim.ID, videos: machineVideos(courseID, taken)}
			service.deps.Logger.Info("videos leased to another machine", "worker", machine.Name, "claim", claim.ID, "chapter", chapterOf(taken[0].Path), "videos", len(taken))
			return claim, true, nil
		}
	}
	delete(service.claims, machine.Name)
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
	// The machine keeps its videos even if its progress cannot be shown.
	leases, err := service.deps.Leases.ListClaim(ctx, claimID, now)
	if err != nil || len(leases) == 0 {
		service.deps.Logger.Warn("progress of a machine not noted", "claim", claimID, "err", err)
		return nil
	}
	service.sawMachine(ctx, leases[0].Worker)
	service.noteProgress(leases[0].Worker, claimID, leases, progress)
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
	service.forgetClaim(claimID)
	service.forgetUploads(claimID)
	service.signalRemote()
	return nil
}

// ReportFailure takes back a video a machine could not encode; this server then encodes it itself.
func (service *Service) ReportFailure(ctx context.Context, claimID, lectureID, reason string) error {
	path, lease, err := service.leasedVideo(ctx, claimID, lectureID)
	if err != nil {
		return err
	}
	service.deps.Logger.Warn("another machine could not encode a video; encoding it here", "path", path, "claim", claimID, "reason", reason)
	service.recordOutcome(ctx, lease, RemoteOutcome{Kind: RemoteFailed, Reason: reason}, 0)
	service.noteVideoDone(claimID, lectureID)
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

// Upload is an encode a machine sends back, whole or one part per request, since a proxy such as Cloudflare caps
// how large a request may be.
type Upload struct {
	Body io.Reader
	// SHA256 is the hex hash of the whole encode, the same with every part.
	SHA256 string
	// Offset is where Body starts in the encode, and Total the encode's size; a zero Total means Body is all of it.
	Offset int64
	Total  int64
}

// remoteUpload is how much of an encode arrived. Its mutex makes a part sent again wait for the first try, whose
// answer may have been lost on the way while the encode was still being checked.
type remoteUpload struct {
	mutex    sync.Mutex
	sha256   string
	hash     hash.Hash
	received int64
	settled  *RemoteOutcome
}

type uploadKey struct{ claimID, lectureID string }

func (service *Service) uploadOf(key uploadKey) *remoteUpload {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	upload, ok := service.uploads[key]
	if !ok {
		upload = &remoteUpload{}
		service.uploads[key] = upload
	}
	return upload
}

func (service *Service) forgetUploads(claimID string) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	maps.DeleteFunc(service.uploads, func(key uploadKey, _ *remoteUpload) bool { return key.claimID == claimID })
}

// AcceptResult receives a machine's encode of a video it holds and replaces the original only once the encode
// is verified: same codec, length and frame size, smaller, the original unchanged meanwhile, and frames that
// look like the original's. The upload goes to a hidden file next to the original, so a bad one changes nothing.
// Until the last part is in, the outcome is RemoteIncomplete.
func (service *Service) AcceptResult(ctx context.Context, claimID, lectureID string, upload Upload) (RemoteOutcome, error) {
	_, _, err := service.leasedVideo(ctx, claimID, lectureID)
	if err != nil && !errors.Is(err, ErrNotLeased) {
		return RemoteOutcome{}, err
	}
	progress, known := service.knownUpload(uploadKey{claimID, lectureID}, err == nil)
	if !known {
		return RemoteOutcome{}, err
	}
	progress.mutex.Lock()
	defer progress.mutex.Unlock()
	if progress.settled != nil && strings.EqualFold(progress.sha256, upload.SHA256) {
		return *progress.settled, nil
	}
	// The wait for an earlier try may have outlasted the lease.
	path, lease, err := service.leasedVideo(ctx, claimID, lectureID)
	if err != nil {
		return RemoteOutcome{}, err
	}
	original, err := service.probe(ctx, path)
	if err != nil {
		return RemoteOutcome{}, fmt.Errorf("read the original %s: %w", path, err)
	}
	temporary := hiddenSibling(path, remoteSuffix)
	isTooLarge := upload.Total >= original.SizeBytes
	if !isTooLarge {
		isComplete, err := service.receive(temporary, progress, upload, original.SizeBytes)
		if err != nil || !isComplete {
			return RemoteOutcome{Kind: RemoteIncomplete}, err
		}
		isTooLarge = progress.received >= original.SizeBytes
	}
	defer service.discard(temporary)
	if !isTooLarge && !strings.EqualFold(hex.EncodeToString(progress.hash.Sum(nil)), upload.SHA256) {
		progress.received = 0
		return RemoteOutcome{}, ErrUploadDamaged
	}
	outcome := service.settleRemote(ctx, claimID, lectureID, lease, original, max(upload.Total, progress.received), temporary)
	progress.sha256, progress.settled = upload.SHA256, &outcome
	return outcome, nil
}

// knownUpload finds an upload, starting one only for a claim that holds the video: without the lease, all that is
// left to give is the outcome of an encode already settled.
func (service *Service) knownUpload(key uploadKey, isLeased bool) (*remoteUpload, bool) {
	if isLeased {
		return service.uploadOf(key), true
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	upload, ok := service.uploads[key]
	return upload, ok
}

// settleRemote checks an encode that arrived whole, and counts it or gives the video back to this server.
func (service *Service) settleRemote(ctx context.Context, claimID, lectureID string, lease Lease, original Media, size int64, temporary string) RemoteOutcome {
	path := lease.Path
	// The upload is in, so the client hanging up from here on must not leave the check half done.
	checkCtx := context.WithoutCancel(ctx)
	courseID, candidate := service.candidateOf(path, original)
	var outcome RemoteOutcome
	var ssimMin float64
	if size >= original.SizeBytes {
		outcome = RemoteOutcome{Kind: RemoteNotWorthIt, Reason: notSmallerReason(size, original.SizeBytes)}
	} else {
		var encoded Media
		outcome, encoded, ssimMin = service.checkRemote(checkCtx, lease, path, original, temporary)
		if outcome.Kind == RemoteCompressed {
			outcome = service.keep(checkCtx, lease, path, temporary, original, encoded, ssimMin)
		}
	}
	service.deps.Logger.Info("another machine's encode received", "path", path, "worker", lease.Worker, "outcome", outcome.Kind, "reason", outcome.Reason, "ssim_min", ssimMin)
	service.recordOutcome(checkCtx, lease, outcome, size)
	service.noteVideoDone(claimID, lectureID)
	switch outcome.Kind {
	case RemoteCompressed:
		service.settle(courseID, candidate, fileResult{kind: fileCompressed, bytesAfter: service.sizeAfter(path)})
	case RemoteStaged:
		service.settle(courseID, candidate, fileResult{kind: fileStaged})
	case RemoteNotWorthIt:
		service.remember(checkCtx, Skip{Path: path, SizeBytes: original.SizeBytes, Reason: outcome.Reason})
		service.settle(courseID, candidate, fileResult{kind: fileNotWorthIt, reason: outcome.Reason})
	case RemoteFailed, RemoteIncomplete:
		service.giveBack(checkCtx, path, claimID)
		return outcome
	}
	service.releaseRemote(checkCtx, path, claimID)
	return outcome
}

// receive writes a part to the temporary file and reports whether the encode is all there. It stops once the file is
// as large as the original, since it could then never be kept.
func (service *Service) receive(temporary string, progress *remoteUpload, upload Upload, originalSize int64) (bool, error) {
	switch {
	case upload.Offset == 0:
		progress.sha256, progress.hash, progress.received, progress.settled = upload.SHA256, sha256.New(), 0, nil
	case !strings.EqualFold(progress.sha256, upload.SHA256) || upload.Offset > progress.received || progress.hash == nil:
		return false, ErrUploadOutOfOrder
	case upload.Offset < progress.received:
		// This part arrived before, and only its answer was lost.
		return false, nil
	}
	// A part cut short must not count, so the hash moves on only once all of it is written.
	cloner, ok := progress.hash.(hash.Cloner)
	if !ok {
		return false, errors.New("the SHA-256 in use cannot be cloned")
	}
	next, err := cloner.Clone()
	if err != nil {
		return false, fmt.Errorf("continue the upload's hash: %w", err)
	}
	limit := originalSize
	if upload.Total > 0 {
		limit = upload.Total
	}
	file, err := service.deps.Files.WriteFrom(temporary, upload.Offset)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", temporary, err)
	}
	written, copyErr := io.Copy(io.MultiWriter(file, next), io.LimitReader(upload.Body, limit-upload.Offset))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return false, fmt.Errorf("receive the encode: %w", err)
	}
	progress.hash = next
	progress.received += written
	return upload.Total == 0 || progress.received == upload.Total, nil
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

// keep stages a verified encode, or swaps it in for a machine that merges automatically, provided the machine still
// holds the lease, so a lease that expired meanwhile and went to this server never has two encodes land on the same video.
func (service *Service) keep(ctx context.Context, lease Lease, path, temporary string, original, encoded Media, ssimMin float64) RemoteOutcome {
	now := service.now()
	held, err := service.deps.Leases.Renew(ctx, path, lease.ClaimID, now.Add(leaseDuration), now)
	if err != nil || !held {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("%v (%v)", ErrNotLeased, err)}
	}
	machine, found, err := service.deps.Machines.FindByName(ctx, lease.Worker)
	if err != nil || !found {
		return RemoteOutcome{Kind: RemoteFailed, Reason: fmt.Sprintf("%v (%v)", ErrMachineNotFound, err)}
	}
	if !machine.MergesAutomatically {
		if err := service.stage(ctx, machine, lease, temporary, encoded, ssimMin); err != nil {
			return RemoteOutcome{Kind: RemoteFailed, Reason: err.Error()}
		}
		return RemoteOutcome{Kind: RemoteStaged}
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
