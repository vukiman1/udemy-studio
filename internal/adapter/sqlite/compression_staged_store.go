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

type CompressionStagedStore struct {
	queries *gen.Queries
}

func NewCompressionStagedStore(database *sql.DB) *CompressionStagedStore {
	return &CompressionStagedStore{queries: gen.New(database)}
}

func (store *CompressionStagedStore) Save(ctx context.Context, staged transcode.Staged) error {
	err := store.queries.SaveStagedCompression(ctx, gen.SaveStagedCompressionParams{
		ID: staged.ID, VideoPath: staged.Path, StagedPath: staged.StagedPath, WorkerName: staged.Worker, StagedAt: staged.At.UnixMilli(),
		SourceSize: staged.SourceSize, SourceMtime: staged.SourceModTime.UnixNano(), BytesAfter: staged.BytesAfter, SsimMin: staged.SSIMMin,
	})
	if err != nil {
		return fmt.Errorf("save the staged encode of %q: %w", staged.Path, err)
	}
	return nil
}

func (store *CompressionStagedStore) List(ctx context.Context) ([]transcode.Staged, error) {
	rows, err := store.queries.ListStagedCompressions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list staged encodes: %w", err)
	}
	staged := make([]transcode.Staged, len(rows))
	for position, row := range rows {
		staged[position] = stagedFromRow(row)
	}
	return staged, nil
}

func (store *CompressionStagedStore) Find(ctx context.Context, id string) (transcode.Staged, bool, error) {
	return foundStaged(store.queries.FindStagedCompression(ctx, id))
}

func (store *CompressionStagedStore) FindOf(ctx context.Context, videoPath string) (transcode.Staged, bool, error) {
	return foundStaged(store.queries.FindStagedCompressionOf(ctx, videoPath))
}

func (store *CompressionStagedStore) Delete(ctx context.Context, id string) error {
	if err := store.queries.DeleteStagedCompression(ctx, id); err != nil {
		return fmt.Errorf("delete staged encode %s: %w", id, err)
	}
	return nil
}

func foundStaged(row gen.CompressionStaged, err error) (transcode.Staged, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return transcode.Staged{}, false, nil
	}
	if err != nil {
		return transcode.Staged{}, false, fmt.Errorf("find staged encode: %w", err)
	}
	return stagedFromRow(row), true, nil
}

func stagedFromRow(row gen.CompressionStaged) transcode.Staged {
	return transcode.Staged{
		ID: row.ID, Path: row.VideoPath, StagedPath: row.StagedPath, Worker: row.WorkerName, At: time.UnixMilli(row.StagedAt),
		SourceSize: row.SourceSize, SourceModTime: time.Unix(0, row.SourceMtime), BytesAfter: row.BytesAfter, SSIMMin: row.SsimMin,
	}
}
