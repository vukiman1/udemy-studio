package googledrive

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

type fixedToken struct{}

func (fixedToken) WithAccessToken(ctx context.Context, call func(context.Context, secret.Secret) error) error {
	return call(ctx, secret.New(testAccessToken))
}

func newTestVault(t *testing.T) (*BackupVault, *fakeDrive) {
	t.Helper()
	drive := &fakeDrive{}
	server := httptest.NewServer(drive)
	t.Cleanup(server.Close)
	drive.uploadAddress = server.URL
	return NewBackupVault(NewFiles(Endpoints{Drive: server.URL + "/drive", Upload: server.URL + "/upload"}, fixedToken{})), drive
}

func draftOf(installationID, content string) learningbackup.Draft {
	return learningbackup.Draft{InstallationID: installationID, Content: []byte(content), Lectures: 312, Notes: 45}
}

func create(t *testing.T, vault *BackupVault, draft learningbackup.Draft) learningbackup.Backup {
	t.Helper()
	backup, err := vault.Create(t.Context(), draft)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return backup
}

func TestTheFirstBackupCreatesItsFolders(t *testing.T) {
	t.Parallel()
	vault, drive := newTestVault(t)
	if _, found, err := vault.Find(t.Context(), "MINE"); found || err != nil {
		t.Fatalf("Find on an empty Drive = %t, %v", found, err)
	}
	backup := create(t, vault, draftOf("MINE", "{}"))
	want := learningbackup.Backup{
		ID: "id-3", InstallationID: "MINE", MD5: "99914b932bd37a50b983c5e7c90ae93b",
		ModifiedAt: time.Date(2026, 12, 29, 7, 20, 0, 0, time.UTC), Lectures: 312, Notes: 45,
	}
	if diff := cmp.Diff(want, backup); diff != "" {
		t.Errorf("backup mismatch (-want +got):\n%s", diff)
	}
	type place struct {
		Name    string
		Parents []string
	}
	var places []place
	for _, file := range drive.files {
		places = append(places, place{file.Name, file.Parents})
	}
	wantPlaces := []place{{"Udemy Studio", nil}, {"backup", []string{"id-1"}}, {"MINE.json", []string{"id-2"}}}
	if diff := cmp.Diff(wantPlaces, places); diff != "" {
		t.Errorf("files on Drive (-want +got):\n%s", diff)
	}
}

func TestALaterBackupUpdatesTheSameFile(t *testing.T) {
	t.Parallel()
	vault, drive := newTestVault(t)
	first := create(t, vault, draftOf("MINE", "first"))
	create(t, vault, draftOf("OTHER", "other"))
	drive.files[0].Name, drive.files[1].Name = "renamed", "renamed too"

	updated, err := vault.Update(t.Context(), first.ID, draftOf("MINE", "second"))
	if err != nil || updated.ID != first.ID || updated.MD5 == first.MD5 {
		t.Fatalf("Update = %+v, %v; want the same file with new content", updated, err)
	}
	found, _, err := vault.Find(t.Context(), "MINE")
	if err != nil || found != updated {
		t.Errorf("Find = %+v, %v; want %+v", found, err, updated)
	}
	if content, err := vault.Read(t.Context(), first.ID); err != nil || string(content) != "second" {
		t.Errorf("Read = %q, %v", content, err)
	}
	if len(drive.files) != 4 {
		t.Errorf("Drive holds %d files, want two folders and two backups", len(drive.files))
	}
}

func TestBackupsAreListedAcrossPages(t *testing.T) {
	t.Parallel()
	vault, _ := newTestVault(t)
	for _, installationID := range []string{"A", "B", "C"} {
		create(t, vault, draftOf(installationID, installationID))
	}
	backups, err := vault.List(t.Context())
	if err != nil || len(backups) != 3 || backups[2].InstallationID != "C" {
		t.Errorf("List = %+v, %v; want all three", backups, err)
	}
}

func TestAnUploadAddressOnAnotherHostIsRefused(t *testing.T) {
	t.Parallel()
	vault, drive := newTestVault(t)
	isReached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { isReached = true }))
	defer elsewhere.Close()
	drive.uploadAddress = elsewhere.URL
	if _, err := vault.Create(t.Context(), draftOf("MINE", "{}")); err == nil || isReached {
		t.Errorf("Create = %v, other host reached: %t; want a refusal before anything is sent", err, isReached)
	}
}

func TestDriveFileErrorsAreNamed(t *testing.T) {
	t.Parallel()
	createBackup := func(ctx context.Context, vault *BackupVault) error {
		_, err := vault.Create(ctx, draftOf("MINE", "{}"))
		return err
	}
	readBackup := func(ctx context.Context, vault *BackupVault) error {
		_, err := vault.Read(ctx, "gone")
		return err
	}
	cases := map[string]struct {
		refusal *reply
		call    func(context.Context, *BackupVault) error
		want    error
	}{
		"Drive is full":     {&reply{status: http.StatusForbidden, body: `{"error":{"errors":[{"reason":"storageQuotaExceeded"}]}}`}, createBackup, googleaccount.ErrDriveFull},
		"token rejected":    {&reply{status: http.StatusUnauthorized}, createBackup, googleaccount.ErrTokenRejected},
		"Drive down":        {&reply{status: http.StatusServiceUnavailable}, createBackup, googleaccount.ErrUnreachable},
		"the file is gone":  {nil, readBackup, learningbackup.ErrBackupNotFound},
		"not allowed there": {&reply{status: http.StatusForbidden, body: `{}`}, readBackup, googleaccount.ErrRefused},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			vault, drive := newTestVault(t)
			drive.refusal = testCase.refusal
			if err := testCase.call(t.Context(), vault); !errors.Is(err, testCase.want) {
				t.Errorf("error = %v, want %v", err, testCase.want)
			}
		})
	}
}
