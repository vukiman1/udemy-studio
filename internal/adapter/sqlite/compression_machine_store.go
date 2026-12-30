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

// Before machines had tokens of their own, one shared token let them all in; it works until it is turned off.
// Tokens are stored only as their SHA-256, so a copy of the database does not let a machine in.
const sharedWorkerTokenKey = "compression_worker_token_sha256"

type CompressionMachineStore struct {
	queries *gen.Queries
}

func NewCompressionMachineStore(database *sql.DB) *CompressionMachineStore {
	return &CompressionMachineStore{queries: gen.New(database)}
}

func (store *CompressionMachineStore) Add(ctx context.Context, id, name string) (bool, error) {
	added, err := store.queries.AddCompressionMachine(ctx, gen.AddCompressionMachineParams{ID: id, Name: name})
	if err != nil {
		return false, fmt.Errorf("add compression machine %q: %w", name, err)
	}
	return added > 0, nil
}

func (store *CompressionMachineStore) List(ctx context.Context) ([]transcode.Machine, error) {
	rows, err := store.queries.ListCompressionMachines(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compression machines: %w", err)
	}
	machines := make([]transcode.Machine, len(rows))
	for position, row := range rows {
		machines[position] = machineFromRow(row)
	}
	return machines, nil
}

func (store *CompressionMachineStore) Find(ctx context.Context, id string) (transcode.Machine, bool, error) {
	return foundMachine(store.queries.FindCompressionMachine(ctx, id))
}

func (store *CompressionMachineStore) FindByName(ctx context.Context, name string) (transcode.Machine, bool, error) {
	return foundMachine(store.queries.FindCompressionMachineByName(ctx, name))
}

func (store *CompressionMachineStore) FindByToken(ctx context.Context, hash string) (transcode.Machine, bool, error) {
	return foundMachine(store.queries.FindCompressionMachineByToken(ctx, sql.NullString{String: hash, Valid: true}))
}

func (store *CompressionMachineStore) SetToken(ctx context.Context, id, hash string) (bool, error) {
	changed, err := store.queries.SetCompressionMachineToken(ctx, gen.SetCompressionMachineTokenParams{ID: id, TokenSha256: sql.NullString{String: hash, Valid: true}})
	if err != nil {
		return false, fmt.Errorf("save the token of compression machine %s: %w", id, err)
	}
	return changed > 0, nil
}

func (store *CompressionMachineStore) SetMerging(ctx context.Context, id string, isAutomatic bool) (bool, error) {
	params := gen.SetCompressionMachineMergingParams{ID: id}
	if isAutomatic {
		params.MergesAutomatically = 1
	}
	changed, err := store.queries.SetCompressionMachineMerging(ctx, params)
	if err != nil {
		return false, fmt.Errorf("save how compression machine %s merges: %w", id, err)
	}
	return changed > 0, nil
}

func (store *CompressionMachineStore) See(ctx context.Context, name string, at time.Time) error {
	err := store.queries.SeeCompressionMachine(ctx, gen.SeeCompressionMachineParams{Name: name, LastSeenAt: sql.NullInt64{Int64: at.UnixMilli(), Valid: true}})
	if err != nil {
		return fmt.Errorf("note when compression machine %q was seen: %w", name, err)
	}
	return nil
}

func (store *CompressionMachineStore) Delete(ctx context.Context, id string) error {
	if err := store.queries.DeleteCompressionMachine(ctx, id); err != nil {
		return fmt.Errorf("delete compression machine %s: %w", id, err)
	}
	return nil
}

func (store *CompressionMachineStore) SharedTokenHash(ctx context.Context) (string, bool, error) {
	value, err := store.queries.GetSetting(ctx, sharedWorkerTokenKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read setting %s: %w", sharedWorkerTokenKey, err)
	}
	return value, true, nil
}

func (store *CompressionMachineStore) DeleteSharedToken(ctx context.Context) error {
	if err := store.queries.DeleteSetting(ctx, sharedWorkerTokenKey); err != nil {
		return fmt.Errorf("delete setting %s: %w", sharedWorkerTokenKey, err)
	}
	return nil
}

func foundMachine(row gen.CompressionMachine, err error) (transcode.Machine, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return transcode.Machine{}, false, nil
	}
	if err != nil {
		return transcode.Machine{}, false, fmt.Errorf("find compression machine: %w", err)
	}
	return machineFromRow(row), true, nil
}

func machineFromRow(row gen.CompressionMachine) transcode.Machine {
	machine := transcode.Machine{ID: row.ID, Name: row.Name, HasToken: row.TokenSha256.Valid, MergesAutomatically: row.MergesAutomatically != 0}
	if row.LastSeenAt.Valid {
		machine.LastSeen = time.UnixMilli(row.LastSeenAt.Int64)
	}
	return machine
}
