package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
)

// The token itself is never stored, only its SHA-256, so a copy of the database does not let a machine in.
const compressionWorkerTokenKey = "compression_worker_token_sha256"

type CompressionTokenStore struct {
	queries *gen.Queries
}

func NewCompressionTokenStore(database *sql.DB) *CompressionTokenStore {
	return &CompressionTokenStore{queries: gen.New(database)}
}

func (store *CompressionTokenStore) WorkerTokenHash(ctx context.Context) (string, bool, error) {
	value, err := store.queries.GetSetting(ctx, compressionWorkerTokenKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read setting %s: %w", compressionWorkerTokenKey, err)
	}
	return value, true, nil
}

func (store *CompressionTokenStore) SaveWorkerTokenHash(ctx context.Context, hash string) error {
	if err := store.queries.PutSetting(ctx, gen.PutSettingParams{Key: compressionWorkerTokenKey, Value: hash}); err != nil {
		return fmt.Errorf("save setting %s: %w", compressionWorkerTokenKey, err)
	}
	return nil
}
