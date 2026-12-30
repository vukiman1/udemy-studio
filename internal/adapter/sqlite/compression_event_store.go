package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

type CompressionEventStore struct {
	queries *gen.Queries
}

func NewCompressionEventStore(database *sql.DB) *CompressionEventStore {
	return &CompressionEventStore{queries: gen.New(database)}
}

func (store *CompressionEventStore) Record(ctx context.Context, event transcode.MachineEvent) error {
	err := store.queries.RecordCompressionEvent(ctx, gen.RecordCompressionEventParams{
		WorkerName: event.Worker, HappenedAt: event.At.UnixMilli(), Kind: string(event.Kind),
		VideoPath: sql.NullString{String: event.Path, Valid: event.Path != ""},
		Videos:    int64(event.Videos), BytesBefore: event.BytesBefore, BytesAfter: event.BytesAfter, Reason: event.Reason,
	})
	if err != nil {
		return fmt.Errorf("record what machine %q did: %w", event.Worker, err)
	}
	return nil
}

func (store *CompressionEventStore) List(ctx context.Context, worker string, limit int) ([]transcode.MachineEvent, error) {
	rows, err := store.queries.ListCompressionEvents(ctx, gen.ListCompressionEventsParams{WorkerName: worker, MaxEvents: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list what machine %q did: %w", worker, err)
	}
	events := make([]transcode.MachineEvent, len(rows))
	for position, row := range rows {
		events[position] = transcode.MachineEvent{
			Worker: row.WorkerName, At: time.UnixMilli(row.HappenedAt), Kind: transcode.MachineEventKind(row.Kind), Path: row.VideoPath.String,
			Videos: int(row.Videos), BytesBefore: row.BytesBefore, BytesAfter: row.BytesAfter, Reason: row.Reason,
		}
	}
	return events, nil
}
