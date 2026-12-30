package transcode

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// ServerWorker names the encodes this server runs itself, in leases and in the history.
	ServerWorker = "server"
	serverClaim  = "server"
	// A lease nobody renews for this long is free again, so a machine that vanished gives its videos back.
	leaseDuration = 3 * time.Minute
	leaseRenewal  = leaseDuration / 3
	// A run waiting on other machines looks this often for a lease one of them let expire.
	leaseRetry = leaseDuration / 6
)

var errLeaseLost = errors.New("lost the lease on the video to another encoder")

// Lease keeps one encoder at a time on a video, whether this server or a machine helping it.
type Lease struct {
	Path    string
	ClaimID string
	Worker  string
	// SourceSize and SourceModTime are the original as it was leased, to tell whether it changed meanwhile.
	SourceSize    int64
	SourceModTime time.Time
	ExpiresAt     time.Time
}

type LeaseStore interface {
	// Acquire takes the video unless another claim holds an unexpired lease on it; it then returns that lease.
	Acquire(ctx context.Context, lease Lease, now time.Time) (holder Lease, acquired bool, err error)
	// Renew extends a lease the claim still holds, and reports false once it has expired or been taken.
	Renew(ctx context.Context, path, claimID string, expiresAt, now time.Time) (bool, error)
	// RenewClaim extends every unexpired lease of a claim, returning how many it still holds.
	RenewClaim(ctx context.Context, claimID string, expiresAt, now time.Time) (int, error)
	// Find returns the lease on a video, expired or not.
	Find(ctx context.Context, path string) (Lease, bool, error)
	Release(ctx context.Context, path, claimID string) error
	ReleaseClaim(ctx context.Context, claimID string) error
	// ReleaseWorker gives back everything a machine holds.
	ReleaseWorker(ctx context.Context, worker string) error
	// ListClaim returns the unexpired leases of a claim.
	ListClaim(ctx context.Context, claimID string, now time.Time) ([]Lease, error)
}

// HistoryEntry records who replaced a video and when, so the encodes of one machine can be found again.
type HistoryEntry struct {
	Path        string
	Worker      string
	FinishedAt  time.Time
	BytesBefore int64
	BytesAfter  int64
	// SSIMMin is the lowest score of the frames compared with the original; zero when none were compared.
	SSIMMin float64
}

// WorkerTotals is what one machine compressed, over all courses.
type WorkerTotals struct {
	Videos      int
	BytesBefore int64
	BytesAfter  int64
}

type HistoryStore interface {
	Record(ctx context.Context, entry HistoryEntry) error
	TotalsByWorker(ctx context.Context) (map[string]WorkerTotals, error)
}

func (service *Service) now() time.Time {
	if service.deps.Now != nil {
		return service.deps.Now()
	}
	return time.Now()
}

// leaseForServer takes a video for this server's own encode, returning the lease of whoever holds it otherwise.
func (service *Service) leaseForServer(ctx context.Context, candidate Candidate) (Lease, bool, error) {
	info, err := service.deps.Files.Stat(candidate.Path)
	if err != nil {
		return Lease{}, false, fmt.Errorf("read the original before leasing it: %w", err)
	}
	now := service.now()
	lease := Lease{
		Path: candidate.Path, ClaimID: serverClaim, Worker: ServerWorker,
		SourceSize: info.Size(), SourceModTime: info.ModTime(), ExpiresAt: now.Add(leaseDuration),
	}
	holder, acquired, err := service.deps.Leases.Acquire(ctx, lease, now)
	if err != nil {
		return Lease{}, false, fmt.Errorf("lease %s: %w", candidate.Path, err)
	}
	return holder, acquired, nil
}

// holdLease renews the server's lease on a video until stop is called, cancelling the encode if the lease is lost.
func (service *Service) holdLease(ctx context.Context, path string) (context.Context, func()) {
	leaseCtx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(service.renewEvery)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				now := service.now()
				held, err := service.deps.Leases.Renew(leaseCtx, path, serverClaim, now.Add(leaseDuration), now)
				if err != nil {
					service.deps.Logger.Warn("could not renew the lease; will try again", "path", path, "err", err)
					continue
				}
				if !held {
					cancel(errLeaseLost)
					return
				}
			}
		}
	}()
	return leaseCtx, func() {
		cancel(nil)
		<-done
		// The encode is over, so releasing must still happen when the run itself was cancelled.
		if err := service.deps.Leases.Release(context.WithoutCancel(ctx), path, serverClaim); err != nil {
			service.deps.Logger.Warn("lease left to expire", "path", path, "err", err)
		}
	}
}

func (service *Service) recordHistory(ctx context.Context, entry HistoryEntry) {
	if err := service.deps.History.Record(ctx, entry); err != nil {
		service.deps.Logger.Warn("compression not recorded in the history", "path", entry.Path, "err", err)
	}
}
