package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

type CompressionLeaseStore struct {
	database *sql.DB
	queries  *gen.Queries
}

func NewCompressionLeaseStore(database *sql.DB) *CompressionLeaseStore {
	return &CompressionLeaseStore{database: database, queries: gen.New(database)}
}

// Acquire clears an expired lease and takes the video in one transaction, so two encoders never both get it.
func (store *CompressionLeaseStore) Acquire(ctx context.Context, lease transcode.Lease, now time.Time) (transcode.Lease, bool, error) {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return transcode.Lease{}, false, fmt.Errorf("begin leasing %q: %w", lease.Path, err)
	}
	holder, acquired, err := acquireLease(ctx, store.queries.WithTx(transaction), lease, now)
	if err != nil {
		return transcode.Lease{}, false, errors.Join(err, transaction.Rollback())
	}
	if err := transaction.Commit(); err != nil {
		return transcode.Lease{}, false, fmt.Errorf("commit the lease on %q: %w", lease.Path, err)
	}
	return holder, acquired, nil
}

func acquireLease(ctx context.Context, queries *gen.Queries, lease transcode.Lease, now time.Time) (transcode.Lease, bool, error) {
	expired := gen.DeleteExpiredCompressionLeaseParams{VideoPath: lease.Path, Now: now.UnixMilli()}
	if err := queries.DeleteExpiredCompressionLease(ctx, expired); err != nil {
		return transcode.Lease{}, false, fmt.Errorf("clear an expired lease on %q: %w", lease.Path, err)
	}
	taken, err := queries.AcquireCompressionLease(ctx, gen.AcquireCompressionLeaseParams{
		VideoPath:   lease.Path,
		ClaimID:     lease.ClaimID,
		WorkerName:  lease.Worker,
		SourceSize:  lease.SourceSize,
		SourceMtime: lease.SourceModTime.UnixNano(),
		ExpiresAt:   lease.ExpiresAt.UnixMilli(),
	})
	if err != nil {
		return transcode.Lease{}, false, fmt.Errorf("lease %q: %w", lease.Path, err)
	}
	if taken > 0 {
		return lease, true, nil
	}
	row, err := queries.FindCompressionLease(ctx, lease.Path)
	if err != nil {
		return transcode.Lease{}, false, fmt.Errorf("read who holds %q: %w", lease.Path, err)
	}
	return leaseFromRow(row), false, nil
}

func (store *CompressionLeaseStore) Renew(ctx context.Context, path, claimID string, expiresAt, now time.Time) (bool, error) {
	renewed, err := store.queries.RenewCompressionLease(ctx, gen.RenewCompressionLeaseParams{
		ExpiresAt: expiresAt.UnixMilli(),
		VideoPath: path,
		ClaimID:   claimID,
		Now:       now.UnixMilli(),
	})
	if err != nil {
		return false, fmt.Errorf("renew the lease on %q: %w", path, err)
	}
	return renewed > 0, nil
}

// Find returns the lease on a video, expired or not.
func (store *CompressionLeaseStore) Find(ctx context.Context, path string) (transcode.Lease, bool, error) {
	row, err := store.queries.FindCompressionLease(ctx, path)
	if errors.Is(err, sql.ErrNoRows) {
		return transcode.Lease{}, false, nil
	}
	if err != nil {
		return transcode.Lease{}, false, fmt.Errorf("find the lease on %q: %w", path, err)
	}
	return leaseFromRow(row), true, nil
}

// RenewClaim extends every unexpired lease of a claim, returning how many it still holds.
func (store *CompressionLeaseStore) RenewClaim(ctx context.Context, claimID string, expiresAt, now time.Time) (int, error) {
	renewed, err := store.queries.RenewCompressionClaim(ctx, gen.RenewCompressionClaimParams{
		ExpiresAt: expiresAt.UnixMilli(),
		ClaimID:   claimID,
		Now:       now.UnixMilli(),
	})
	if err != nil {
		return 0, fmt.Errorf("renew the leases of claim %q: %w", claimID, err)
	}
	return int(renewed), nil
}

func (store *CompressionLeaseStore) Release(ctx context.Context, path, claimID string) error {
	if err := store.queries.ReleaseCompressionLease(ctx, gen.ReleaseCompressionLeaseParams{VideoPath: path, ClaimID: claimID}); err != nil {
		return fmt.Errorf("release the lease on %q: %w", path, err)
	}
	return nil
}

func (store *CompressionLeaseStore) ReleaseClaim(ctx context.Context, claimID string) error {
	if err := store.queries.ReleaseCompressionClaim(ctx, claimID); err != nil {
		return fmt.Errorf("release the leases of claim %q: %w", claimID, err)
	}
	return nil
}

func (store *CompressionLeaseStore) ReleaseWorker(ctx context.Context, worker string) error {
	if err := store.queries.ReleaseCompressionWorker(ctx, worker); err != nil {
		return fmt.Errorf("release the leases of %q: %w", worker, err)
	}
	return nil
}

func (store *CompressionLeaseStore) ListClaim(ctx context.Context, claimID string, now time.Time) ([]transcode.Lease, error) {
	rows, err := store.queries.ListCompressionClaim(ctx, gen.ListCompressionClaimParams{ClaimID: claimID, Now: now.UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("list the leases of claim %q: %w", claimID, err)
	}
	leases := make([]transcode.Lease, len(rows))
	for position, row := range rows {
		leases[position] = leaseFromRow(row)
	}
	return leases, nil
}

func leaseFromRow(row gen.CompressionLease) transcode.Lease {
	return transcode.Lease{
		Path:          row.VideoPath,
		ClaimID:       row.ClaimID,
		Worker:        row.WorkerName,
		SourceSize:    row.SourceSize,
		SourceModTime: time.Unix(0, row.SourceMtime),
		ExpiresAt:     time.UnixMilli(row.ExpiresAt),
	}
}
