package googledrive

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
)

const mebibyte = 1 << 20

var testCourse = archive.CatalogCourse{ID: "c0ffee", Dir: "Let's học Go", Title: "Let's học Go"}

type testDrive struct {
	*fakeDrive
	client *Files
	waits  []time.Duration
}

func newTestDrive(t *testing.T) *testDrive {
	t.Helper()
	drive := &testDrive{fakeDrive: &fakeDrive{}}
	server := httptest.NewServer(drive)
	t.Cleanup(server.Close)
	drive.uploadAddress = server.URL
	drive.client = NewFiles(Endpoints{Drive: server.URL + "/drive", Upload: server.URL + "/upload"}, fixedToken{})
	drive.client.wait = func(_ context.Context, delay time.Duration) error {
		drive.waits = append(drive.waits, delay)
		return nil
	}
	return drive
}

func (drive *testDrive) open(t *testing.T) archive.Shelf {
	t.Helper()
	shelf, err := NewCourseVault(drive.client).Open(t.Context(), testCourse)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return shelf
}

func (drive *testDrive) named(name string) []fakeFile {
	var found []fakeFile
	for _, file := range drive.files {
		if file.Name == name {
			found = append(found, file)
		}
	}
	return found
}

func put(t *testing.T, shelf archive.Shelf, path string, content []byte) int64 {
	t.Helper()
	var sent int64
	_, err := shelf.Put(t.Context(), archive.Upload{
		Path: path, ContentType: "video/mp4", Content: bytes.NewReader(content), SizeBytes: int64(len(content)),
		OnSent: func(delta int64) { sent += delta },
	})
	if err != nil {
		t.Fatalf("Put(%s): %v", path, err)
	}
	return sent
}

func largeContent() []byte {
	content := make([]byte, 20*mebibyte)
	for position := range content {
		content[position] = byte(position / 1000)
	}
	return content
}

func TestLargeFileContinuesFromWhatDriveReceived(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	drive.interrupt = func(put int, content []byte) (int, *reply) {
		if put == 2 {
			return mebibyte, &reply{isCut: true}
		}
		return len(content), nil
	}
	content := largeContent()
	sent := put(t, drive.open(t), "01 A/001.mp4", content)
	if stored := drive.named("001.mp4"); len(stored) != 1 || !bytes.Equal(stored[0].content, content) {
		t.Fatalf("Drive holds %d copies, or other bytes", len(stored))
	}
	if sent != int64(len(content)) || drive.receivedBytes != len(content) {
		t.Errorf("reported %d bytes and received %d, want %d once each", sent, drive.receivedBytes, len(content))
	}
}

func TestLosingTheLastAnswerDoesNotDuplicateTheFile(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	drive.interrupt = func(_ int, content []byte) (int, *reply) { return len(content), &reply{isCut: true} }
	put(t, drive.open(t), "01 A/001.mp4", []byte("video"))
	if stored := drive.named("001.mp4"); len(stored) != 1 || drive.contentPuts != 1 {
		t.Errorf("%d copies after %d sends, want one of each", len(stored), drive.contentPuts)
	}
}

func TestRateLimitIsWaitedOut(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	limited := &reply{status: http.StatusForbidden, body: `{"error":{"errors":[{"reason":"userRateLimitExceeded"}]}}`}
	drive.interrupt = func(put int, content []byte) (int, *reply) {
		if put <= 2 {
			return 0, limited
		}
		return len(content), nil
	}
	put(t, drive.open(t), "01 A/001.mp4", []byte("video"))
	if diff := cmp.Diff([]time.Duration{time.Second, 2 * time.Second}, drive.waits); diff != "" {
		t.Errorf("waits (-want +got):\n%s", diff)
	}
}

func TestEmptyFileIsStored(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	put(t, drive.open(t), "01 A/empty.txt", nil)
	if stored := drive.named("empty.txt"); len(stored) != 1 || len(drive.open(t).Files()) != 1 {
		t.Errorf("Drive holds %d copies of the empty file, want 1", len(stored))
	}
}

func TestCourseIsFoundAfterItsFolderIsRenamedAndMoved(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	shelf := drive.open(t)
	put(t, shelf, "01 A/thumbnails/001.jpg", []byte("frame"))
	if err := shelf.WriteCatalog(t.Context(), []byte(`{"format":1}`)); err != nil {
		t.Fatalf("WriteCatalog: %v", err)
	}
	folder := drive.index(drive.named("Let's học Go")[0].ID)
	drive.files[folder].Name, drive.files[folder].Parents = "Go sau này", []string{"elsewhere"}

	reopened := drive.open(t)
	put(t, reopened, "02 B/002.mp4", []byte("video"))
	want := []archive.StoredFile{
		{ID: drive.named("001.jpg")[0].ID, PathKey: archive.PathKey("01 A/thumbnails/001.jpg"), SizeBytes: 5, MD5: drive.named("001.jpg")[0].MD5Checksum},
	}
	if diff := cmp.Diff(want, reopened.Files()); diff != "" {
		t.Errorf("files (-want +got):\n%s", diff)
	}
	if chapter := drive.named("02 B"); len(chapter) != 1 || chapter[0].Parents[0] != drive.files[folder].ID {
		t.Errorf("the new chapter is not in the renamed folder: %+v", chapter)
	}
	if raw, found, err := reopened.ReadCatalog(t.Context()); string(raw) != `{"format":1}` || !found || err != nil {
		t.Errorf("ReadCatalog = %s, %t, %v", raw, found, err)
	}
}

func TestTrashedFileIsNoLongerListed(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	shelf := drive.open(t)
	put(t, shelf, "01 A/001.mp4", []byte("video"))
	put(t, shelf, "01 A/002.mp4", []byte("other"))
	if err := shelf.Trash(t.Context(), drive.named("001.mp4")[0].ID); err != nil {
		t.Fatalf("Trash: %v", err)
	}
	if remaining := drive.open(t).Files(); len(remaining) != 1 || remaining[0].ID != drive.named("002.mp4")[0].ID {
		t.Errorf("listed files = %+v, want only 002.mp4", remaining)
	}
}

func TestBackupAndCourseShareOneRootFolder(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	shelf := drive.open(t)
	var senders sync.WaitGroup
	senders.Go(func() { create(t, NewBackupVault(drive.client), draftOf("MINE", "{}")) })
	senders.Go(func() { put(t, shelf, "01 A/001.mp4", []byte("video")) })
	senders.Wait()
	if roots := drive.named("Udemy Studio"); len(roots) != 1 {
		t.Errorf("%d root folders, want 1", len(roots))
	}
}

func TestTwoCatalogsOfOneCourseAreRefused(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	for range 2 {
		shelf, err := NewCourseVault(drive.client).Open(t.Context(), testCourse)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		shelf.(*courseShelf).catalogIDs = nil
		if err := shelf.WriteCatalog(t.Context(), []byte("{}")); err != nil {
			t.Fatalf("WriteCatalog: %v", err)
		}
	}
	if _, _, err := drive.open(t).ReadCatalog(t.Context()); !errors.Is(err, archive.ErrSeveralCatalogs) {
		t.Errorf("ReadCatalog = %v, want %v", err, archive.ErrSeveralCatalogs)
	}
}
