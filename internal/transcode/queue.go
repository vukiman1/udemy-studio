package transcode

import (
	"context"
	"errors"
)

// QueuedCourse is a course being compressed or waiting to be, with the chapters chosen.
type QueuedCourse struct {
	CourseID string
	Chapters []string
}

// QueueStore remembers the queue, so that a restart carries on with it.
type QueueStore interface {
	// Save keeps the place of a course already there.
	Save(ctx context.Context, queued QueuedCourse) error
	Remove(ctx context.Context, courseID string) error
	List(ctx context.Context) ([]QueuedCourse, error)
}

type noQueueStore struct{}

func (noQueueStore) Save(context.Context, QueuedCourse) error     { return nil }
func (noQueueStore) Remove(context.Context, string) error         { return nil }
func (noQueueStore) List(context.Context) ([]QueuedCourse, error) { return nil, nil }

// resumeQueue starts what the last run of the server left unfinished; videos compressed by then are not planned again.
func (service *Service) resumeQueue(ctx context.Context) {
	queue, err := service.deps.Queue.List(ctx)
	if err != nil {
		service.deps.Logger.Warn("could not read the compressions left unfinished", "err", err)
		return
	}
	for _, queued := range queue {
		run, err := service.Start(ctx, queued.CourseID, queued.Chapters)
		switch {
		case ctx.Err() != nil || errors.Is(err, ErrAlreadyQueued):
		case errors.Is(err, ErrCourseNotFound), errors.Is(err, ErrUnknownChapter), errors.Is(err, ErrNoChapters):
			service.deps.Logger.Warn("dropped an unfinished compression whose files are gone", "course", queued.CourseID, "err", err)
			service.forgetQueued(ctx, queued.CourseID)
		case err != nil:
			service.deps.Logger.Warn("could not resume a compression", "course", queued.CourseID, "err", err)
		default:
			service.deps.Logger.Info("compression resumed", "course", queued.CourseID, "videos", run.Total)
			if run.State == StateDone {
				service.forgetQueued(ctx, queued.CourseID)
			}
		}
	}
}

func (service *Service) forgetQueued(ctx context.Context, courseID string) {
	if err := service.deps.Queue.Remove(context.WithoutCancel(ctx), courseID); err != nil {
		service.deps.Logger.Warn("a finished compression will be looked at again after a restart", "course", courseID, "err", err)
	}
}
