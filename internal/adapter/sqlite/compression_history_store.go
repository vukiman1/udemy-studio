package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

type CompressionHistoryStore struct {
	queries *gen.Queries
}

func NewCompressionHistoryStore(database *sql.DB) *CompressionHistoryStore {
	return &CompressionHistoryStore{queries: gen.New(database)}
}

func (store *CompressionHistoryStore) Record(ctx context.Context, entry transcode.HistoryEntry) error {
	err := store.queries.RecordCompressionHistory(ctx, gen.RecordCompressionHistoryParams{
		VideoPath:   entry.Path,
		WorkerName:  entry.Worker,
		FinishedAt:  formatTime(entry.FinishedAt),
		BytesBefore: entry.BytesBefore,
		BytesAfter:  entry.BytesAfter,
		SsimMin:     sql.NullFloat64{Float64: entry.SSIMMin, Valid: entry.SSIMMin > 0},
	})
	if err != nil {
		return fmt.Errorf("record the compression of %q: %w", entry.Path, err)
	}
	return nil
}

func (store *CompressionHistoryStore) Find(ctx context.Context, path string) (transcode.HistoryEntry, bool, error) {
	row, err := store.queries.FindCompressionHistory(ctx, path)
	if errors.Is(err, sql.ErrNoRows) {
		return transcode.HistoryEntry{}, false, nil
	}
	if err != nil {
		return transcode.HistoryEntry{}, false, fmt.Errorf("find the compression of %q: %w", path, err)
	}
	finishedAt, err := parseTime(row.FinishedAt)
	if err != nil {
		return transcode.HistoryEntry{}, false, fmt.Errorf("read when %q was compressed: %w", path, err)
	}
	return transcode.HistoryEntry{
		Path: row.VideoPath, Worker: row.WorkerName, FinishedAt: finishedAt,
		BytesBefore: row.BytesBefore, BytesAfter: row.BytesAfter, SSIMMin: row.SsimMin.Float64,
	}, true, nil
}

func (store *CompressionHistoryStore) TotalsByWorker(ctx context.Context) (map[string]transcode.WorkerTotals, error) {
	rows, err := store.queries.TotalCompressionHistory(ctx)
	if err != nil {
		return nil, fmt.Errorf("add up what each machine compressed: %w", err)
	}
	totals := make(map[string]transcode.WorkerTotals, len(rows))
	for _, row := range rows {
		totals[row.WorkerName] = transcode.WorkerTotals{Videos: int(row.Videos), BytesBefore: row.BytesBefore, BytesAfter: row.BytesAfter}
	}
	return totals, nil
}
