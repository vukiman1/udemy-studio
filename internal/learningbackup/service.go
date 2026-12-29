package learningbackup

import (
	"context"
	"crypto/md5" //nolint:gosec // reason: compared with the checksum Drive reports, not used for security
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

const (
	checkInterval     = time.Minute
	minBackupInterval = 10 * time.Minute
	recheckInterval   = 24 * time.Hour
)

var (
	ErrBackupNotFound = errors.New("the backup is no longer on Google Drive")
	ErrDamagedUpload  = errors.New("the backup arrived damaged on Google Drive")
)

type Backup struct {
	ID             string
	InstallationID string
	MD5            string
	ModifiedAt     time.Time
	Lectures       int
	Notes          int
}

type Draft struct {
	InstallationID string
	Content        []byte
	Lectures       int
	Notes          int
}

type Installation struct {
	ID           string
	LastMD5      string
	LastBackupAt *time.Time
	PendingMD5   string
	ReplacedID   string
}

type ListedBackup struct {
	Backup
	IsThisInstallation bool
	IsSuggested        bool
}

type Status struct {
	LastBackupAt *time.Time
	Failure      string
}

type Restored struct {
	Lectures int
	Notes    int
}

type Vault interface {
	Find(ctx context.Context, installationID string) (Backup, bool, error)
	List(ctx context.Context) ([]Backup, error)
	Create(ctx context.Context, draft Draft) (Backup, error)
	Update(ctx context.Context, id string, draft Draft) (Backup, error)
	Read(ctx context.Context, id string) ([]byte, error)
}

type LearningStore interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	Apply(ctx context.Context, plan func(local Snapshot) Changes) (Changes, error)
}

type InstallationStore interface {
	Load(ctx context.Context, email string) (Installation, bool, error)
	Save(ctx context.Context, email string, installation Installation) error
}

type Account interface {
	View(ctx context.Context) (googleaccount.View, error)
}

type Deps struct {
	Account       Account
	Vault         Vault
	Learning      LearningStore
	Installations InstallationStore
	KeyRenames    func() map[string]string
	Now           func() time.Time
	Logger        *slog.Logger
}

type Service struct {
	deps Deps

	working      sync.Mutex
	email        string
	attemptedAt  time.Time
	confirmedAt  time.Time
	confirmedMD5 string

	mutex   sync.Mutex
	failure accountFailure
}

type accountFailure struct {
	email  string
	reason string
}

func NewService(deps Deps) *Service { return &Service{deps: deps} }

func (service *Service) Run(ctx context.Context) error {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		service.backUpWhenDue(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (service *Service) Status(ctx context.Context) (Status, error) {
	email, err := service.signedInEmail(ctx)
	if err != nil || email == "" {
		return Status{}, err
	}
	installation, _, err := service.deps.Installations.Load(ctx, email)
	if err != nil {
		return Status{}, err
	}
	status := Status{LastBackupAt: installation.LastBackupAt}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.failure.email == email {
		status.Failure = service.failure.reason
	}
	return status, nil
}

func (service *Service) Backups(ctx context.Context) ([]ListedBackup, error) {
	backups, err := service.deps.Vault.List(ctx)
	if err != nil {
		return nil, err
	}
	email, err := service.signedInEmail(ctx)
	if err != nil {
		return nil, err
	}
	installation, _, err := service.deps.Installations.Load(ctx, email)
	if err != nil {
		return nil, err
	}
	local, err := service.deps.Learning.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(backups, func(a, b Backup) int { return b.ModifiedAt.Compare(a.ModifiedAt) })
	suggested := suggestedIndex(backups, installation, local)
	listed := make([]ListedBackup, 0, len(backups))
	for index, backup := range backups {
		listed = append(listed, ListedBackup{
			Backup:             backup,
			IsThisInstallation: backup.InstallationID == installation.ID,
			IsSuggested:        index == suggested,
		})
	}
	return listed, nil
}

func suggestedIndex(newestFirst []Backup, installation Installation, local Snapshot) int {
	replaced := slices.IndexFunc(newestFirst, func(backup Backup) bool {
		return installation.ReplacedID != "" && backup.InstallationID == installation.ReplacedID
	})
	if replaced >= 0 || !local.IsEmpty() {
		return replaced
	}
	return slices.IndexFunc(newestFirst, func(backup Backup) bool { return backup.Lectures+backup.Notes > 0 })
}

func (service *Service) Restore(ctx context.Context, id string) (Restored, error) {
	service.working.Lock()
	defer service.working.Unlock()
	backups, err := service.deps.Vault.List(ctx)
	if err != nil {
		return Restored{}, err
	}
	index := slices.IndexFunc(backups, func(backup Backup) bool { return backup.ID == id })
	if index < 0 {
		return Restored{}, ErrBackupNotFound
	}
	raw, err := service.deps.Vault.Read(ctx, id)
	if err != nil {
		return Restored{}, err
	}
	incoming, err := Decode(raw)
	if err != nil {
		return Restored{}, err
	}
	changes, err := service.deps.Learning.Apply(ctx, func(local Snapshot) Changes {
		return Merge(local, incoming, service.deps.KeyRenames())
	})
	if err != nil {
		return Restored{}, fmt.Errorf("restore backup %s: %w", id, err)
	}
	if err := service.forgetReplaced(ctx, backups[index].InstallationID); err != nil {
		return Restored{}, err
	}
	return Restored{Lectures: len(changes.Progress), Notes: len(changes.NewNotes) + len(changes.EditedNotes)}, nil
}

func (service *Service) forgetReplaced(ctx context.Context, restoredID string) error {
	email, err := service.signedInEmail(ctx)
	if err != nil {
		return err
	}
	installation, found, err := service.deps.Installations.Load(ctx, email)
	if err != nil || !found || installation.ReplacedID != restoredID {
		return err
	}
	installation.ReplacedID = ""
	return service.deps.Installations.Save(ctx, email, installation)
}

func (service *Service) backUpWhenDue(ctx context.Context) {
	service.working.Lock()
	defer service.working.Unlock()
	email, err := service.signedInEmail(ctx)
	if err != nil {
		service.deps.Logger.Warn("Google account not read before a backup", "err", err)
		return
	}
	if email != service.email {
		service.email, service.attemptedAt, service.confirmedMD5 = email, time.Time{}, ""
	}
	if email == "" || service.deps.Now().Sub(service.attemptedAt) < minBackupInterval {
		return
	}
	service.report(ctx, service.backUp(ctx))
}

func (service *Service) signedInEmail(ctx context.Context) (string, error) {
	view, err := service.deps.Account.View(ctx)
	if err != nil || view.State != googleaccount.StateSignedIn {
		return "", err
	}
	return view.Email, nil
}

func (service *Service) backUp(ctx context.Context) error {
	snapshot, err := service.deps.Learning.Snapshot(ctx)
	if err != nil {
		return err
	}
	content, err := Encode(snapshot)
	if err != nil {
		return err
	}
	checksum := md5Hex(content)
	if checksum == service.confirmedMD5 && service.deps.Now().Sub(service.confirmedAt) < recheckInterval {
		return nil
	}
	service.attemptedAt = service.deps.Now()
	if _, err := Decode(content); err != nil {
		return err
	}
	draft := Draft{Content: content, Lectures: len(snapshot.Progress), Notes: len(snapshot.Notes)}
	if err := service.send(ctx, draft, checksum); err != nil {
		return err
	}
	service.confirmedAt, service.confirmedMD5 = service.deps.Now(), checksum
	return nil
}

func (service *Service) send(ctx context.Context, draft Draft, checksum string) error {
	installation, found, err := service.deps.Installations.Load(ctx, service.email)
	if err != nil {
		return err
	}
	if !found {
		installation.ID = rand.Text()
	}
	existing, isStored, err := service.deps.Vault.Find(ctx, installation.ID)
	switch {
	case err != nil:
		return err
	case !isStored && draft.Lectures+draft.Notes == 0:
		return nil
	case isStored && existing.MD5 == checksum:
		return service.markSent(ctx, installation, existing)
	case isStored && installation.hasSent(existing.MD5):
		installation.LastMD5 = existing.MD5
	case isStored:
		installation, existing = Installation{ID: rand.Text(), ReplacedID: installation.ID}, Backup{}
	}
	installation.PendingMD5 = checksum
	if err := service.deps.Installations.Save(ctx, service.email, installation); err != nil {
		return err
	}
	draft.InstallationID = installation.ID
	stored, err := service.upload(ctx, existing.ID, draft)
	if err != nil {
		return err
	}
	if stored.MD5 != checksum {
		return ErrDamagedUpload
	}
	return service.markSent(ctx, installation, stored)
}

func (service *Service) upload(ctx context.Context, existingID string, draft Draft) (Backup, error) {
	if existingID == "" {
		return service.deps.Vault.Create(ctx, draft)
	}
	return service.deps.Vault.Update(ctx, existingID, draft)
}

func (service *Service) markSent(ctx context.Context, installation Installation, stored Backup) error {
	installation.LastMD5, installation.LastBackupAt, installation.PendingMD5 = stored.MD5, &stored.ModifiedAt, ""
	return service.deps.Installations.Save(ctx, service.email, installation)
}

func (installation Installation) hasSent(checksum string) bool {
	return checksum == installation.LastMD5 || checksum == installation.PendingMD5
}

func (service *Service) report(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	failure := accountFailure{email: service.email}
	if err != nil {
		service.deps.Logger.Warn("progress and notes not backed up", "err", err)
		failure.reason = err.Error()
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	service.failure = failure
}

func md5Hex(content []byte) string {
	sum := md5.Sum(content) //nolint:gosec // reason: compared with the checksum Drive reports, not used for security
	return hex.EncodeToString(sum[:])
}
