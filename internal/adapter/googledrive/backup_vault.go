package googledrive

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/vukiman1/udemy-studio/internal/learningbackup"
)

const (
	rootFolderName   = "Udemy Studio"
	backupFolderName = "backup"

	labelKey          = "udemyStudio"
	rootLabel         = "root"
	backupFolderLabel = "backups"
	backupLabel       = "backup"

	installationKey = "installation"
	lecturesKey     = "lectures"
	notesKey        = "notes"
)

type BackupVault struct {
	files *Files
}

func NewBackupVault(endpoints Endpoints, access AccessTokens) *BackupVault {
	return &BackupVault{files: NewFiles(endpoints, access)}
}

func (vault *BackupVault) Find(ctx context.Context, installationID string) (learningbackup.Backup, bool, error) {
	found, err := vault.files.search(ctx, map[string]string{labelKey: backupLabel, installationKey: installationID})
	if err != nil || len(found) == 0 {
		return learningbackup.Backup{}, false, err
	}
	backup, err := toBackup(found[0])
	return backup, err == nil, err
}

func (vault *BackupVault) List(ctx context.Context) ([]learningbackup.Backup, error) {
	found, err := vault.files.search(ctx, map[string]string{labelKey: backupLabel})
	if err != nil {
		return nil, err
	}
	backups := make([]learningbackup.Backup, 0, len(found))
	for _, stored := range found {
		backup, err := toBackup(stored)
		if err != nil {
			return nil, err
		}
		backups = append(backups, backup)
	}
	return backups, nil
}

func (vault *BackupVault) Create(ctx context.Context, draft learningbackup.Draft) (learningbackup.Backup, error) {
	folderID, err := vault.folder(ctx)
	if err != nil {
		return learningbackup.Backup{}, err
	}
	described := describe(draft)
	described.Name, described.Parents = draft.InstallationID+".json", []string{folderID}
	stored, err := vault.files.create(ctx, described, draft.Content)
	if err != nil {
		return learningbackup.Backup{}, err
	}
	return toBackup(stored)
}

func (vault *BackupVault) Update(ctx context.Context, id string, draft learningbackup.Draft) (learningbackup.Backup, error) {
	stored, err := vault.files.update(ctx, id, describe(draft), draft.Content)
	if err != nil {
		return learningbackup.Backup{}, nameMissing(err)
	}
	return toBackup(stored)
}

func (vault *BackupVault) Read(ctx context.Context, id string) ([]byte, error) {
	content, err := vault.files.read(ctx, id)
	return content, nameMissing(err)
}

func (vault *BackupVault) folder(ctx context.Context) (string, error) {
	found, err := vault.files.search(ctx, map[string]string{labelKey: backupFolderLabel})
	if err != nil {
		return "", err
	}
	if len(found) > 0 {
		return found[0].ID, nil
	}
	rootID, err := vault.root(ctx)
	if err != nil {
		return "", err
	}
	created, err := vault.files.createFolder(ctx, metadata{
		Name:          backupFolderName,
		Parents:       []string{rootID},
		AppProperties: map[string]string{labelKey: backupFolderLabel},
	})
	return created.ID, err
}

func (vault *BackupVault) root(ctx context.Context) (string, error) {
	found, err := vault.files.search(ctx, map[string]string{labelKey: rootLabel})
	if err != nil {
		return "", err
	}
	if len(found) > 0 {
		return found[0].ID, nil
	}
	created, err := vault.files.createFolder(ctx, metadata{Name: rootFolderName, AppProperties: map[string]string{labelKey: rootLabel}})
	return created.ID, err
}

func describe(draft learningbackup.Draft) metadata {
	return metadata{AppProperties: map[string]string{
		labelKey:        backupLabel,
		installationKey: draft.InstallationID,
		lecturesKey:     strconv.Itoa(draft.Lectures),
		notesKey:        strconv.Itoa(draft.Notes),
	}}
}

func toBackup(stored file) (learningbackup.Backup, error) {
	lectures, lecturesErr := strconv.Atoi(stored.AppProperties[lecturesKey])
	written, notesErr := strconv.Atoi(stored.AppProperties[notesKey])
	if err := errors.Join(lecturesErr, notesErr); err != nil {
		return learningbackup.Backup{}, fmt.Errorf("read the labels of backup %s: %w", stored.ID, err)
	}
	return learningbackup.Backup{
		ID:             stored.ID,
		InstallationID: stored.AppProperties[installationKey],
		MD5:            stored.MD5Checksum,
		ModifiedAt:     stored.ModifiedTime,
		Lectures:       lectures,
		Notes:          written,
	}, nil
}

func nameMissing(err error) error {
	if errors.Is(err, errFileNotFound) {
		return learningbackup.ErrBackupNotFound
	}
	return err
}
