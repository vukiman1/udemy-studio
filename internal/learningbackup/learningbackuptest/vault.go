package learningbackuptest

import (
	"context"
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/learningbackup"
)

type storedBackup struct {
	backup  learningbackup.Backup
	content []byte
}

type Vault struct {
	mutex          sync.Mutex
	files          []storedBackup
	err            error
	areRepliesLost bool
	calls          int
	otherDrives    map[string][]storedBackup
	email          string
}

func (vault *Vault) Fail(err error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.err, vault.areRepliesLost = err, false
}

func (vault *Vault) LoseReplies(err error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.err, vault.areRepliesLost = err, true
}

func (vault *Vault) Switch(email string) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	if vault.otherDrives == nil {
		vault.otherDrives = map[string][]storedBackup{}
	}
	vault.otherDrives[vault.email] = vault.files
	vault.email, vault.files = email, vault.otherDrives[email]
}

func (vault *Vault) DeleteAll() {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.files = nil
}

func (vault *Vault) Calls() int {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	return vault.calls
}

func (vault *Vault) Contents() []string {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	contents := make([]string, 0, len(vault.files))
	for _, file := range vault.files {
		contents = append(contents, string(file.content))
	}
	return contents
}

func (vault *Vault) Add(draft learningbackup.Draft) learningbackup.Backup {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	return vault.add(draft)
}

func (vault *Vault) Find(_ context.Context, installationID string) (learningbackup.Backup, bool, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.calls++
	if vault.err != nil && !vault.areRepliesLost {
		return learningbackup.Backup{}, false, vault.err
	}
	for _, file := range vault.files {
		if file.backup.InstallationID == installationID {
			return file.backup, true, nil
		}
	}
	return learningbackup.Backup{}, false, nil
}

func (vault *Vault) List(context.Context) ([]learningbackup.Backup, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.calls++
	if vault.err != nil {
		return nil, vault.err
	}
	backups := make([]learningbackup.Backup, 0, len(vault.files))
	for _, file := range vault.files {
		backups = append(backups, file.backup)
	}
	return backups, nil
}

func (vault *Vault) Create(_ context.Context, draft learningbackup.Draft) (learningbackup.Backup, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.calls++
	if vault.err != nil && !vault.areRepliesLost {
		return learningbackup.Backup{}, vault.err
	}
	return vault.add(draft), vault.err
}

func (vault *Vault) Update(_ context.Context, id string, draft learningbackup.Draft) (learningbackup.Backup, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.calls++
	if vault.err != nil && !vault.areRepliesLost {
		return learningbackup.Backup{}, vault.err
	}
	index := vault.index(id)
	if index < 0 {
		return learningbackup.Backup{}, learningbackup.ErrBackupNotFound
	}
	vault.files[index] = store(id, draft)
	return vault.files[index].backup, vault.err
}

func (vault *Vault) Read(_ context.Context, id string) ([]byte, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.calls++
	if vault.err != nil {
		return nil, vault.err
	}
	index := vault.index(id)
	if index < 0 {
		return nil, learningbackup.ErrBackupNotFound
	}
	return vault.files[index].content, nil
}

func (vault *Vault) add(draft learningbackup.Draft) learningbackup.Backup {
	file := store(fmt.Sprintf("file-%d", len(vault.files)+1), draft)
	vault.files = append(vault.files, file)
	return file.backup
}

func (vault *Vault) index(id string) int {
	return slices.IndexFunc(vault.files, func(file storedBackup) bool { return file.backup.ID == id })
}

func store(id string, draft learningbackup.Draft) storedBackup {
	sum := md5.Sum(draft.Content) //nolint:gosec // reason: Drive reports MD5, it is not used for security
	return storedBackup{content: draft.Content, backup: learningbackup.Backup{
		ID:             id,
		InstallationID: draft.InstallationID,
		MD5:            hex.EncodeToString(sum[:]),
		ModifiedAt:     time.Now(),
		Lectures:       draft.Lectures,
		Notes:          draft.Notes,
	}}
}
