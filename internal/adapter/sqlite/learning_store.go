package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
)

type LearningStore struct {
	database *sql.DB
}

func NewLearningStore(database *sql.DB) *LearningStore {
	return &LearningStore{database: database}
}

func (store *LearningStore) Snapshot(ctx context.Context) (learningbackup.Snapshot, error) {
	var snapshot learningbackup.Snapshot
	err := store.inTransaction(ctx, func(queries *gen.Queries) error {
		var err error
		snapshot, err = readLearning(ctx, queries)
		return err
	})
	return snapshot, err
}

func (store *LearningStore) Apply(ctx context.Context, plan func(local learningbackup.Snapshot) learningbackup.Changes) (learningbackup.Changes, error) {
	var changes learningbackup.Changes
	err := store.inTransaction(ctx, func(queries *gen.Queries) error {
		local, err := readLearning(ctx, queries)
		if err != nil {
			return err
		}
		changes = plan(local)
		return writeLearning(ctx, queries, changes)
	})
	if err != nil {
		return learningbackup.Changes{}, err
	}
	return changes, nil
}

func (store *LearningStore) inTransaction(ctx context.Context, work func(queries *gen.Queries) error) error {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin progress and notes transaction: %w", err)
	}
	if err := work(gen.New(transaction)); err != nil {
		return errors.Join(err, transaction.Rollback())
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit progress and notes: %w", err)
	}
	return nil
}

func readLearning(ctx context.Context, queries *gen.Queries) (learningbackup.Snapshot, error) {
	records, err := (&ProgressStore{queries: queries}).All(ctx)
	if err != nil {
		return learningbackup.Snapshot{}, err
	}
	written, err := (&NotesStore{queries: queries}).All(ctx)
	if err != nil {
		return learningbackup.Snapshot{}, err
	}
	return learningbackup.Snapshot{Progress: records, Notes: written}, nil
}

func writeLearning(ctx context.Context, queries *gen.Queries, changes learningbackup.Changes) error {
	progressStore, notesStore := &ProgressStore{queries: queries}, &NotesStore{queries: queries}
	for _, record := range changes.Progress {
		if err := progressStore.Upsert(ctx, record); err != nil {
			return err
		}
	}
	for _, note := range changes.NewNotes {
		if _, err := notesStore.Create(ctx, note); err != nil {
			return err
		}
	}
	for _, note := range changes.EditedNotes {
		if _, err := notesStore.UpdateBody(ctx, note.ID, note.Body, note.UpdatedAt); err != nil {
			return fmt.Errorf("restore note %d: %w", note.ID, err)
		}
	}
	return nil
}
