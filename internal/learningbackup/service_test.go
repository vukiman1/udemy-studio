package learningbackup_test

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/learningbackup/learningbackuptest"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

const learnerEmail = "learner@example.com"

type machine struct {
	*learningbackup.Service
	learning      *learningbackuptest.LearningStore
	installations *learningbackuptest.InstallationStore
	account       *learningbackuptest.Account
}

func (machine machine) status(t *testing.T) learningbackup.Status {
	t.Helper()
	status, err := machine.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	return status
}

func startMachine(t *testing.T, vault *learningbackuptest.Vault, snapshot learningbackup.Snapshot, installations *learningbackuptest.InstallationStore) machine {
	t.Helper()
	learning, account := learningbackuptest.NewLearningStore(snapshot), learningbackuptest.NewAccount(learnerEmail)
	service := learningbackup.NewService(learningbackup.Deps{
		Account:       account,
		Vault:         vault,
		Learning:      learning,
		Installations: installations,
		KeyRenames:    func() map[string]string { return nil },
		Now:           time.Now,
		Logger:        slog.New(slog.DiscardHandler),
	})
	go func() { _ = service.Run(t.Context()) }()
	synctest.Wait()
	return machine{Service: service, learning: learning, installations: installations, account: account}
}

func wait(duration time.Duration) {
	time.Sleep(duration)
	synctest.Wait()
}

func studied() learningbackup.Snapshot {
	return learningbackup.Snapshot{
		Progress: []progress.Record{completed(watched("a", 119, studiedAt), studiedAt), watched("b", 10, studiedAt)},
		Notes:    []notes.Note{written("a", "SYN", studiedAt, studiedAt)},
	}
}

func suggested(t *testing.T, service *learningbackup.Service) string {
	t.Helper()
	backups, err := service.Backups(t.Context())
	if err != nil {
		t.Fatalf("Backups: %v", err)
	}
	for _, backup := range backups {
		if backup.IsSuggested {
			return backup.ID
		}
	}
	return ""
}

func TestChangesAreBackedUpAtMostEveryTenMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		studying := startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		wait(time.Minute)
		first := vault.Contents()
		if len(first) != 1 || studying.status(t).LastBackupAt == nil {
			t.Fatalf("after a minute: %d backups, status %+v; want the first one sent", len(first), studying.status(t))
		}
		wait(time.Minute)
		studying.learning.SaveProgress(watched("b", 60, studiedAt.Add(time.Hour)))
		wait(7 * time.Minute)
		if diff := cmp.Diff(first, vault.Contents()); diff != "" {
			t.Errorf("sent again within ten minutes:\n%s", diff)
		}
		wait(2 * time.Minute)
		if contents := vault.Contents(); len(contents) != 1 || contents[0] == first[0] {
			t.Errorf("after ten minutes: %d backups, want the same one updated", len(contents))
		}
		calls := vault.Calls()
		wait(12 * time.Hour)
		if vault.Calls() != calls {
			t.Errorf("%d calls to Drive in half a day without changes, want none", vault.Calls()-calls)
		}
	})
}

func TestANewInstallationWithoutProgressSendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		startMachine(t, vault, learningbackup.Snapshot{}, &learningbackuptest.InstallationStore{})
		wait(time.Hour)
		if contents := vault.Contents(); len(contents) != 0 {
			t.Errorf("an empty installation sent %v", contents)
		}
	})
}

func TestOlderDataNeverOverwritesANewerBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault, installations := &learningbackuptest.Vault{}, &learningbackuptest.InstallationStore{}
		original := startMachine(t, vault, studied(), installations)
		wait(time.Minute)
		oldInstallation, _, _ := installations.Load(t.Context(), learnerEmail)
		original.learning.SaveProgress(watched("b", 60, studiedAt.Add(time.Hour)))
		wait(time.Hour)
		newer := vault.Contents()[0]

		oldInstallations := &learningbackuptest.InstallationStore{}
		if err := oldInstallations.Save(t.Context(), learnerEmail, oldInstallation); err != nil {
			t.Fatalf("Save: %v", err)
		}
		restored := startMachine(t, vault, studied(), oldInstallations)
		restored.learning.SaveProgress(watched("c", 5, studiedAt))
		wait(time.Hour)

		contents := vault.Contents()
		if len(contents) != 2 || contents[0] != newer {
			t.Fatalf("Drive holds %d backups, want the newer one untouched next to a new one", len(contents))
		}
		if id := suggested(t, restored.Service); id != "file-1" {
			t.Errorf("suggested backup = %q, want the newer file-1", id)
		}
		if _, err := restored.Restore(t.Context(), "file-1"); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if id := suggested(t, restored.Service); id != "" {
			t.Errorf("still suggesting %q after restoring it", id)
		}
	})
}

func TestAFailedBackupIsShownAndTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		vault.Fail(googleaccount.ErrUnreachable)
		studying := startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		wait(time.Minute)
		if status := studying.status(t); !strings.Contains(status.Failure, googleaccount.ErrUnreachable.Error()) || status.LastBackupAt != nil {
			t.Errorf("status while offline = %+v", status)
		}
		vault.Fail(nil)
		wait(11 * time.Minute)
		if status := studying.status(t); status.Failure != "" || status.LastBackupAt == nil {
			t.Errorf("status once back online = %+v", status)
		}
	})
}

func TestALostReplyDoesNotLeaveASecondBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		studying := startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		studying.learning.SaveProgress(watched("b", 60, studiedAt.Add(time.Hour)))
		vault.LoseReplies(googleaccount.ErrUnreachable)
		wait(11 * time.Minute)
		vault.Fail(nil)
		studying.learning.SaveProgress(watched("b", 90, studiedAt.Add(2*time.Hour)))
		wait(11 * time.Minute)
		if contents := vault.Contents(); len(contents) != 1 || !strings.Contains(contents[0], `"positionSeconds":90`) {
			t.Errorf("Drive holds %v, want one backup with the last change", contents)
		}
	})
}

func TestRestoringMergesTheChosenBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		wait(time.Minute)
		empty := startMachine(t, vault, learningbackup.Snapshot{}, &learningbackuptest.InstallationStore{})
		id := suggested(t, empty.Service)
		restored, err := empty.Restore(t.Context(), id)
		if err != nil || restored != (learningbackup.Restored{Lectures: 2, Notes: 1}) {
			t.Fatalf("Restore(%q) = %+v, %v; want 2 lectures and 1 note", id, restored, err)
		}
		again, err := empty.Restore(t.Context(), id)
		if err != nil || again != (learningbackup.Restored{}) {
			t.Errorf("restoring again = %+v, %v; want nothing left to change", again, err)
		}
		if snapshot, _ := empty.learning.Snapshot(t.Context()); len(snapshot.Progress) != 2 || len(snapshot.Notes) != 1 {
			t.Errorf("machine after two restores = %+v", snapshot)
		}
		if _, err := empty.Restore(t.Context(), "no-such-file"); !errors.Is(err, learningbackup.ErrBackupNotFound) {
			t.Errorf("Restore of an unknown id = %v, want ErrBackupNotFound", err)
		}
	})
}

func TestAnUnreadableBackupChangesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		broken := vault.Add(learningbackup.Draft{InstallationID: "elsewhere", Content: []byte(`{"schema":1,"progress":[{}]}`), Lectures: 1})
		studying := startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		before, _ := studying.learning.Snapshot(t.Context())
		if _, err := studying.Restore(t.Context(), broken.ID); !errors.Is(err, learningbackup.ErrUnreadableBackup) {
			t.Errorf("Restore = %v, want ErrUnreadableBackup", err)
		}
		after, _ := studying.learning.Snapshot(t.Context())
		if diff := cmp.Diff(before, after); diff != "" {
			t.Errorf("the machine changed:\n%s", diff)
		}
	})
}

func TestADeletedBackupIsSentAgainWithinADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		vault.DeleteAll()
		wait(25 * time.Hour)
		if contents := vault.Contents(); len(contents) != 1 {
			t.Errorf("Drive holds %d backups a day after the only one was deleted, want it back", len(contents))
		}
	})
}

func TestComingBackToAnAccountKeepsItsBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault := &learningbackuptest.Vault{}
		vault.Switch(learnerEmail)
		studying := startMachine(t, vault, studied(), &learningbackuptest.InstallationStore{})
		switchTo := func(email string) {
			studying.account.Switch(email)
			vault.Switch(email)
		}
		switchTo("other@example.com")
		if status := studying.status(t); status.LastBackupAt != nil {
			t.Errorf("the other account shows a backup it never received: %+v", status)
		}
		studying.learning.SaveProgress(watched("b", 60, studiedAt.Add(time.Hour)))
		wait(time.Hour)
		switchTo(learnerEmail)
		wait(time.Hour)
		if contents := vault.Contents(); len(contents) != 1 || !strings.Contains(contents[0], `"positionSeconds":60`) {
			t.Errorf("the first account holds %d backups, want its own one updated", len(contents))
		}
		if id := suggested(t, studying.Service); id != "" {
			t.Errorf("suggests its own backup %q", id)
		}
	})
}

func TestARestartWhileOfflineStillShowsTheLastBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vault, installations := &learningbackuptest.Vault{}, &learningbackuptest.InstallationStore{}
		before := startMachine(t, vault, studied(), installations).status(t)
		vault.Fail(googleaccount.ErrUnreachable)
		wait(time.Hour)
		after := startMachine(t, vault, studied(), installations).status(t)
		if before.LastBackupAt == nil || after.LastBackupAt == nil || !after.LastBackupAt.Equal(*before.LastBackupAt) || after.Failure == "" {
			t.Errorf("status after an offline restart = %+v, want the failure and the time in %+v", after, before)
		}
	})
}
