package transcode

import (
	"context"
	"slices"
	"strings"
	"time"
)

type VideoState string

const (
	VideoWaiting     VideoState = "waiting"
	VideoDownloading VideoState = "downloading"
	VideoEncoding    VideoState = "encoding"
	VideoUploading   VideoState = "uploading"
)

// VideoProgress is what a helping machine last said about a video it holds.
type VideoProgress struct {
	LectureID string
	State     VideoState
	Encoded   time.Duration
}

type WorkerVideo struct {
	CourseID     string
	LectureID    string
	Chapter      string
	LectureTitle string
	State        VideoState
	Encoded      time.Duration
	Length       time.Duration
}

// WorkerStatus is a machine that asked for work since the server started.
type WorkerStatus struct {
	Worker
	LastSeen time.Time
	// IsOnline is false once the machine has been silent for as long as a lease lasts.
	IsOnline bool
	// Finished counts the videos it settled since the server started.
	Finished int
	Videos   []WorkerVideo
}

type workerEntry struct {
	status  WorkerStatus
	claimID string
}

// Workers lists the machines that asked for work since the server started, by name, and whether a token lets any in.
func (service *Service) Workers(ctx context.Context) ([]WorkerStatus, bool, error) {
	_, isEnabled, err := service.deps.Tokens.WorkerTokenHash(ctx)
	if err != nil {
		return nil, false, err
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	statuses := make([]WorkerStatus, 0, len(service.workers))
	for _, entry := range service.workers {
		status := entry.status
		status.IsOnline = now.Sub(status.LastSeen) < leaseDuration
		status.Videos = nil
		if status.IsOnline {
			status.Videos = slices.Clone(entry.status.Videos)
		}
		statuses = append(statuses, status)
	}
	slices.SortFunc(statuses, func(a, b WorkerStatus) int { return strings.Compare(a.Name, b.Name) })
	return statuses, isEnabled, nil
}

// sawWorker notes a machine asking for work and what it was given; the caller holds the mutex.
func (service *Service) sawWorker(worker Worker, courseID string, claim Claim) {
	entry, ok := service.workers[worker.Name]
	if !ok {
		entry = &workerEntry{}
		service.workers[worker.Name] = entry
	}
	entry.claimID = claim.ID
	entry.status.Worker = worker
	entry.status.LastSeen = service.now()
	entry.status.Videos = make([]WorkerVideo, len(claim.Videos))
	for position, video := range claim.Videos {
		entry.status.Videos[position] = WorkerVideo{
			CourseID: courseID, LectureID: video.LectureID, Chapter: video.Chapter, LectureTitle: video.LectureTitle,
			State: VideoWaiting, Length: video.Duration,
		}
	}
}

// updateWorker changes the machine working on a claim; one the server does not know, as after a restart, is left out.
func (service *Service) updateWorker(claimID string, change func(status *WorkerStatus)) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	for _, entry := range service.workers {
		if entry.claimID == claimID {
			entry.status.LastSeen = service.now()
			change(&entry.status)
			return
		}
	}
}

func (service *Service) noteProgress(claimID string, progress []VideoProgress) {
	service.updateWorker(claimID, func(status *WorkerStatus) {
		for _, reported := range progress {
			for position := range status.Videos {
				if status.Videos[position].LectureID == reported.LectureID {
					status.Videos[position].State = reported.State
					status.Videos[position].Encoded = reported.Encoded
				}
			}
		}
	})
}

// noteVideoDone takes a video off a machine's list, counting it unless the encode was given up.
func (service *Service) noteVideoDone(claimID, lectureID string, isSettled bool) {
	service.updateWorker(claimID, func(status *WorkerStatus) {
		status.Videos = slices.DeleteFunc(status.Videos, func(video WorkerVideo) bool { return video.LectureID == lectureID })
		if isSettled {
			status.Finished++
		}
	})
}
