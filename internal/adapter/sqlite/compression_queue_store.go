package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

type CompressionQueueStore struct {
	queries *gen.Queries
}

func NewCompressionQueueStore(database *sql.DB) *CompressionQueueStore {
	return &CompressionQueueStore{queries: gen.New(database)}
}

func (store *CompressionQueueStore) Save(ctx context.Context, queued transcode.QueuedCourse) error {
	chapters, err := json.Marshal(queued.Chapters)
	if err != nil {
		return fmt.Errorf("encode the chapters of %s: %w", queued.CourseID, err)
	}
	if err := store.queries.SaveQueuedCompression(ctx, gen.SaveQueuedCompressionParams{CourseID: queued.CourseID, Chapters: string(chapters)}); err != nil {
		return fmt.Errorf("save the queued compression of %s: %w", queued.CourseID, err)
	}
	return nil
}

func (store *CompressionQueueStore) Remove(ctx context.Context, courseID string) error {
	if err := store.queries.RemoveQueuedCompression(ctx, courseID); err != nil {
		return fmt.Errorf("remove the queued compression of %s: %w", courseID, err)
	}
	return nil
}

func (store *CompressionQueueStore) List(ctx context.Context) ([]transcode.QueuedCourse, error) {
	rows, err := store.queries.ListQueuedCompressions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list queued compressions: %w", err)
	}
	queue := make([]transcode.QueuedCourse, len(rows))
	for position, row := range rows {
		queue[position].CourseID = row.CourseID
		if err := json.Unmarshal([]byte(row.Chapters), &queue[position].Chapters); err != nil {
			return nil, fmt.Errorf("read the chapters of %s: %w", row.CourseID, err)
		}
	}
	return queue, nil
}
