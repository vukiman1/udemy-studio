package transcode

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"time"

	"github.com/vukiman1/udemy-studio/internal/library"
)

// stagingDir holds encodes waiting to be merged, one folder per machine. It is hidden at the root of the library, where
// no scan or course looks, and on the same disk, so merging is a rename.
const stagingDir = ".compressed"

var (
	ErrStagedNotFound = errors.New("this encode is not waiting any more")
	errStagedChanged  = errors.New("the compressed file changed since it was checked")
	errSourceChanged  = errors.New("the original changed or is gone since it was encoded")
)

// Staged is a machine's verified encode waiting to replace its original.
type Staged struct {
	ID string
	// Path is the original, and StagedPath the encode, both relative to the library.
	Path       string
	StagedPath string
	Worker     string
	At         time.Time
	// SourceSize and SourceModTime are the original as it was encoded.
	SourceSize    int64
	SourceModTime time.Time
	BytesAfter    int64
	SSIMMin       float64
}

// StagedStore keeps at most one staged encode per video.
type StagedStore interface {
	Save(ctx context.Context, staged Staged) error
	List(ctx context.Context) ([]Staged, error)
	Find(ctx context.Context, id string) (Staged, bool, error)
	FindOf(ctx context.Context, videoPath string) (Staged, bool, error)
	Delete(ctx context.Context, id string) error
}

// StagedVideo is a staged encode with where its lecture stands in the library.
type StagedVideo struct {
	Staged
	CourseID     string
	CourseTitle  string
	Chapter      string
	LectureID    string
	LectureTitle string
	// Problem says why it cannot be merged; empty when it can.
	Problem string
}

// StagedFailure is an encode that could not be merged or discarded.
type StagedFailure struct {
	ID     string
	Reason string
}

// stage keeps a verified encode aside; the caller holds the lease on the video. The record comes first, so a crash
// leaves at worst a record without its file, which planning ignores, and never a file nobody knows of.
func (service *Service) stage(ctx context.Context, machine Machine, lease Lease, temporary string, encoded Media, ssimMin float64) error {
	service.staging.Lock()
	defer service.staging.Unlock()
	if earlier, found, err := service.deps.Staged.FindOf(ctx, lease.Path); err != nil {
		return err
	} else if found {
		if err := service.dropStaged(ctx, earlier); err != nil {
			return err
		}
	}
	staged := Staged{
		ID: rand.Text(), Path: lease.Path, Worker: lease.Worker, At: service.now(),
		SourceSize: lease.SourceSize, SourceModTime: lease.SourceModTime, BytesAfter: encoded.SizeBytes, SSIMMin: ssimMin,
	}
	folder := path.Join(stagingDir, machine.ID)
	staged.StagedPath = path.Join(folder, staged.ID+path.Ext(lease.Path))
	if err := service.deps.Files.MkdirAll(folder, stagingDirMode); err != nil {
		return fmt.Errorf("make the folder for encodes waiting to be merged: %w", err)
	}
	if err := service.deps.Staged.Save(ctx, staged); err != nil {
		return err
	}
	if err := service.deps.Files.Rename(temporary, staged.StagedPath); err != nil {
		return errors.Join(fmt.Errorf("keep the encode: %w", err), service.deps.Staged.Delete(ctx, staged.ID))
	}
	return nil
}

func (service *Service) dropStaged(ctx context.Context, staged Staged) error {
	if err := service.deps.Files.Remove(staged.StagedPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete the encode: %w", err)
	}
	return service.deps.Staged.Delete(ctx, staged.ID)
}

// problemWith tells why a staged encode cannot be merged now.
func (service *Service) problemWith(staged Staged) error {
	if info, err := service.deps.Files.Stat(staged.StagedPath); err != nil || info.Size() != staged.BytesAfter {
		return errStagedChanged
	}
	info, err := service.deps.Files.Stat(staged.Path)
	if err != nil || info.Size() != staged.SourceSize || !info.ModTime().Equal(staged.SourceModTime) {
		return errSourceChanged
	}
	return nil
}

// isStaged reports whether a video has an encode that can be merged, so nobody encodes it again meanwhile.
func (service *Service) isStaged(ctx context.Context, videoPath string) (bool, error) {
	staged, found, err := service.deps.Staged.FindOf(ctx, videoPath)
	if err != nil || !found {
		return false, err
	}
	return service.problemWith(staged) == nil, nil
}

// StagedVideos lists every encode waiting to be merged, in library order.
func (service *Service) StagedVideos(ctx context.Context) ([]StagedVideo, error) {
	all, err := service.deps.Staged.List(ctx)
	if err != nil {
		return nil, err
	}
	places := map[string]StagedVideo{}
	if len(all) > 0 {
		places = lecturePlaces(service.deps.Catalog.Current())
	}
	videos := make([]StagedVideo, len(all))
	for position, staged := range all {
		video, ok := places[staged.Path]
		if !ok {
			video = StagedVideo{Chapter: chapterOf(staged.Path), LectureTitle: path.Base(staged.Path)}
		}
		video.Staged = staged
		if problem := service.problemWith(staged); problem != nil {
			video.Problem = problem.Error()
		}
		videos[position] = video
	}
	return videos, nil
}

func lecturePlaces(scanned *library.Library) map[string]StagedVideo {
	places := map[string]StagedVideo{}
	for _, course := range scanned.Courses {
		for _, chapter := range course.Chapters {
			for _, lecture := range chapter.Lectures {
				if lecture.VideoPath != "" {
					places[lecture.VideoPath] = StagedVideo{
						CourseID: course.ID, CourseTitle: course.Title, Chapter: chapterOf(lecture.VideoPath),
						LectureID: lecture.ID, LectureTitle: lecture.Title,
					}
				}
			}
		}
	}
	return places
}

// StagedPath is where a staged encode can be read from, to compare it with the original.
func (service *Service) StagedPath(ctx context.Context, id string) (string, error) {
	staged, found, err := service.deps.Staged.Find(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("%w: %s", ErrStagedNotFound, id)
	}
	return staged.StagedPath, nil
}

// Merge replaces the originals of staged encodes, which cannot be undone, and returns those it could not.
func (service *Service) Merge(ctx context.Context, ids []string) []StagedFailure {
	merged := stagedTally{}
	failures := service.eachStaged(ctx, ids, func(ctx context.Context, staged Staged) error {
		if err := service.merge(ctx, staged); err != nil {
			return err
		}
		merged.add(staged)
		return nil
	})
	service.recordTally(ctx, MachineMerged, merged)
	// Reading the merged videos now keeps the library page from calling them unchecked. The survey does it on its own
	// time, so machines sending encodes meanwhile are not kept waiting.
	service.Resurvey()
	return failures
}

func (service *Service) merge(ctx context.Context, staged Staged) error {
	if err := service.problemWith(staged); err != nil {
		return err
	}
	if err := service.deps.Files.Rename(staged.StagedPath, staged.Path); err != nil {
		return fmt.Errorf("replace the original: %w", err)
	}
	service.recordSaving(ctx, staged.Path, staged.SourceSize, staged.BytesAfter)
	service.recordHistory(ctx, HistoryEntry{
		Path: staged.Path, Worker: staged.Worker, FinishedAt: staged.At,
		BytesBefore: staged.SourceSize, BytesAfter: staged.BytesAfter, SSIMMin: staged.SSIMMin,
	})
	if err := service.deps.Staged.Delete(ctx, staged.ID); err != nil {
		// The original is replaced already; the record without a file is ignored and can be discarded.
		service.deps.Logger.Warn("a merged encode is still listed as waiting", "path", staged.Path, "err", err)
	}
	service.countMerged(staged)
	return nil
}

// Discard deletes staged encodes and keeps the originals. In a course being compressed, this server encodes them again.
func (service *Service) Discard(ctx context.Context, ids []string) []StagedFailure {
	discarded := stagedTally{}
	failures := service.eachStaged(ctx, ids, func(ctx context.Context, staged Staged) error {
		if err := service.dropStaged(ctx, staged); err != nil {
			return err
		}
		service.encodeHereAgain(staged.Path)
		discarded.add(staged)
		return nil
	})
	service.recordTally(ctx, MachineDiscarded, discarded)
	return failures
}

// eachStaged changes staged encodes one at a time. The client hanging up does not leave one half done.
func (service *Service) eachStaged(ctx context.Context, ids []string, change func(context.Context, Staged) error) []StagedFailure {
	service.deps.StartGate.Lock()
	defer service.deps.StartGate.Unlock()
	service.staging.Lock()
	defer service.staging.Unlock()
	ctx = context.WithoutCancel(ctx)
	var failures []StagedFailure
	for _, id := range ids {
		staged, found, err := service.deps.Staged.Find(ctx, id)
		if err == nil && !found {
			err = ErrStagedNotFound
		}
		if err == nil {
			err = change(ctx, staged)
		}
		if err != nil {
			service.deps.Logger.Warn("staged encode left as it is", "id", id, "path", staged.Path, "err", err)
			failures = append(failures, StagedFailure{ID: id, Reason: err.Error()})
		}
	}
	return failures
}

// countMerged moves a video from the waiting to the saved ones of the run that counted it.
func (service *Service) countMerged(staged Staged) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if run, ok := service.stagedIn[staged.Path]; ok {
		delete(service.stagedIn, staged.Path)
		run.Staged--
		run.BytesBefore += staged.SourceSize
		run.BytesAfter += staged.BytesAfter
	}
}

// encodeHereAgain takes a discarded video out of the run that counted it, which encodes it here if it is still going.
func (service *Service) encodeHereAgain(videoPath string) {
	service.mutex.Lock()
	if run, ok := service.stagedIn[videoPath]; ok {
		delete(service.stagedIn, videoPath)
		run.Staged--
		run.Finished--
		if work, ok := service.work[run.CourseID]; ok && service.runs[run.CourseID] == run {
			work.serverOnly[videoPath] = true
			delete(work.settled, videoPath)
		}
	}
	service.mutex.Unlock()
	service.signalRemote()
}
