package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
)

const installationSettingPrefix = "learning_backup_installation:"

type savedInstallation struct {
	ID           string     `json:"id"`
	LastMD5      string     `json:"lastMd5"`
	LastBackupAt *time.Time `json:"lastBackupAt,omitempty"`
	PendingMD5   string     `json:"pendingMd5"`
	ReplacedID   string     `json:"replacedId"`
}

type InstallationStore struct {
	queries *gen.Queries
}

func NewInstallationStore(database *sql.DB) *InstallationStore {
	return &InstallationStore{queries: gen.New(database)}
}

func (store *InstallationStore) Load(ctx context.Context, email string) (learningbackup.Installation, bool, error) {
	value, err := store.queries.GetSetting(ctx, installationSettingPrefix+email)
	if errors.Is(err, sql.ErrNoRows) {
		return learningbackup.Installation{}, false, nil
	}
	if err != nil {
		return learningbackup.Installation{}, false, fmt.Errorf("read the backup installation: %w", err)
	}
	var saved savedInstallation
	if err := json.Unmarshal([]byte(value), &saved); err != nil {
		return learningbackup.Installation{}, false, fmt.Errorf("decode the backup installation: %w", err)
	}
	return learningbackup.Installation(saved), true, nil
}

func (store *InstallationStore) Save(ctx context.Context, email string, installation learningbackup.Installation) error {
	value, err := json.Marshal(savedInstallation(installation))
	if err != nil {
		return fmt.Errorf("encode the backup installation: %w", err)
	}
	if err := store.queries.PutSetting(ctx, gen.PutSettingParams{Key: installationSettingPrefix + email, Value: string(value)}); err != nil {
		return fmt.Errorf("save the backup installation: %w", err)
	}
	return nil
}
