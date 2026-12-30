package transcode

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"time"
)

const (
	// A re-encode is kept only when it plays as long as the original, give or take this.
	durationTolerance = 500 * time.Millisecond
	temporarySuffix   = ".h265.tmp"
	stagingDirMode    = 0o755
)

type fileResultKind int

const (
	fileCompressed fileResultKind = iota
	// fileStaged is an encode waiting to be merged, so nothing is saved yet.
	fileStaged
	fileNotWorthIt
	fileFailed
	fileCancelled
)

type fileResult struct {
	kind       fileResultKind
	reason     string
	bytesAfter int64
}

func (result fileResult) applyTo(run *Run, candidate Candidate) {
	switch result.kind {
	case fileCancelled:
		return
	case fileCompressed:
		run.BytesBefore += candidate.Media.SizeBytes
		run.BytesAfter += result.bytesAfter
	case fileStaged:
		run.Staged++
	case fileNotWorthIt:
		run.Skipped = append(run.Skipped, Outcome{Path: candidate.Path, LectureTitle: candidate.LectureTitle, Reason: result.reason})
	case fileFailed:
		run.Failed = append(run.Failed, Outcome{Path: candidate.Path, LectureTitle: candidate.LectureTitle, Reason: result.reason})
	}
	run.Finished++
}

// compressUnlessElsewhere encodes a video while this server holds its lease, so no other machine works on it
// meanwhile. It returns false, leaving the video for later, while another machine holds the lease.
func (service *Service) compressUnlessElsewhere(ctx context.Context, courseID string, candidate Candidate) bool {
	if service.isSettled(courseID, candidate.Path) {
		return true
	}
	_, acquired, err := service.leaseForServer(ctx, candidate)
	switch {
	case ctx.Err() != nil:
		return true
	case err != nil:
		service.settle(courseID, candidate, fileResult{kind: fileFailed, reason: err.Error()})
		return true
	case !acquired:
		return false
	}
	leaseCtx, release := service.holdLease(ctx, candidate.Path)
	defer release()
	// A machine that vanished halfway through sending its encode leaves the part it sent.
	service.discard(hiddenSibling(candidate.Path, remoteSuffix))
	// Another machine's result may have been counted between its lease ending and this one starting.
	if service.isSettled(courseID, candidate.Path) {
		return true
	}
	// A result may also land while the course is being planned, as just after a restart. Whether it waits is asked before
	// the codec: one merged in between is then H.265 already, and is never encoded a second time.
	switch isStaged, err := service.isStaged(ctx, candidate.Path); {
	case err != nil:
		service.settle(courseID, candidate, fileResult{kind: fileFailed, reason: err.Error()})
		return true
	case isStaged:
		service.settle(courseID, candidate, fileResult{kind: fileStaged})
		return true
	}
	if media, err := service.probe(ctx, candidate.Path); err == nil && media.Codec == HEVCCodec {
		service.settle(courseID, candidate, fileResult{kind: fileNotWorthIt, reason: "already H.265"})
		return true
	}
	service.update(courseID, func(run *Run) {
		run.Current = &Current{Chapter: chapterOf(candidate.Path), LectureTitle: candidate.LectureTitle, Length: candidate.Media.Duration}
	})
	result := service.compressFile(leaseCtx, candidate, func(encoded time.Duration) {
		service.update(courseID, func(run *Run) {
			if run.Current != nil {
				run.Current.Encoded = encoded
			}
		})
	})
	if result.kind == fileCancelled && ctx.Err() == nil && errors.Is(context.Cause(leaseCtx), errLeaseLost) {
		result = fileResult{kind: fileFailed, reason: errLeaseLost.Error()}
	}
	service.update(courseID, func(run *Run) { run.Current = nil })
	service.settle(courseID, candidate, result)
	return true
}

// compressFile encodes next to the original, under a hidden name the library scan ignores, and swaps it in only once verified.
func (service *Service) compressFile(ctx context.Context, candidate Candidate, onProgress func(time.Duration)) fileResult {
	temporary := hiddenSibling(candidate.Path, temporarySuffix)
	defer service.discard(temporary)
	err := service.deps.Encoder.Encode(ctx, candidate.Path, temporary, onProgress)
	if ctx.Err() != nil {
		return fileResult{kind: fileCancelled}
	}
	if err != nil {
		return fileResult{kind: fileFailed, reason: err.Error()}
	}
	// The encode is done, so a cancel from here on must not turn the check of it into a failure.
	verifyCtx := context.WithoutCancel(ctx)
	encoded, err := service.deps.Prober.Probe(verifyCtx, temporary)
	if err != nil {
		return fileResult{kind: fileFailed, reason: fmt.Sprintf("probe the encoded file: %v", err)}
	}
	if reason, verdict := judgeEncode(candidate.Media, encoded); verdict != encodeKept {
		service.remember(verifyCtx, Skip{Path: candidate.Path, SizeBytes: candidate.Media.SizeBytes, Reason: reason})
		return fileResult{kind: fileNotWorthIt, reason: reason}
	}
	if err := service.deps.Files.Rename(temporary, candidate.Path); err != nil {
		return fileResult{kind: fileFailed, reason: fmt.Sprintf("replace the original: %v", err)}
	}
	service.recordSaving(verifyCtx, candidate.Path, candidate.Media.SizeBytes, encoded.SizeBytes)
	service.recordHistory(verifyCtx, HistoryEntry{
		Path: candidate.Path, Worker: ServerWorker, FinishedAt: service.now(),
		BytesBefore: candidate.Media.SizeBytes, BytesAfter: encoded.SizeBytes,
	})
	if info, err := service.deps.Files.Stat(candidate.Path); err == nil {
		service.cache.store(candidate.Path, info, encoded, nil)
	}
	return fileResult{kind: fileCompressed, bytesAfter: encoded.SizeBytes}
}

type encodeVerdict int

const (
	encodeKept encodeVerdict = iota
	// encodeDiffers is an encode that does not play like the original, which another encode may still fix.
	encodeDiffers
	encodeNotSmaller
)

func judgeEncode(original, encoded Media) (string, encodeVerdict) {
	switch drift := (encoded.Duration - original.Duration).Abs(); {
	case encoded.Codec != HEVCCodec:
		return fmt.Sprintf("encoded as %s, not %s", encoded.Codec, HEVCCodec), encodeDiffers
	case drift > durationTolerance:
		return fmt.Sprintf("length differs by %s", drift.Round(time.Millisecond)), encodeDiffers
	// Zero means ffprobe gave no size, as for videos read before it was asked for one.
	case original.Width != 0 && (encoded.Width != original.Width || encoded.Height != original.Height):
		return fmt.Sprintf("encoded at %dx%d, not %dx%d", encoded.Width, encoded.Height, original.Width, original.Height), encodeDiffers
	case encoded.SizeBytes >= original.SizeBytes:
		return notSmallerReason(encoded.SizeBytes, original.SizeBytes), encodeNotSmaller
	}
	return "", encodeKept
}

func notSmallerReason(encoded, original int64) string {
	return fmt.Sprintf("H.265 would be %d bytes, not smaller than %d", encoded, original)
}

// hiddenSibling names a temporary file next to a video, hidden so the library scan ignores it.
func hiddenSibling(videoPath, suffix string) string {
	return path.Join(path.Dir(videoPath), "."+path.Base(videoPath)+suffix)
}

func (service *Service) discard(temporary string) {
	if err := service.deps.Files.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		service.deps.Logger.Warn("leftover temporary encode", "path", temporary, "err", err)
	}
}

func (service *Service) remember(ctx context.Context, skip Skip) {
	if err := service.deps.Skips.Save(ctx, skip); err != nil {
		service.deps.Logger.Warn("will encode this video again next time", "path", skip.Path, "err", err)
	}
}
