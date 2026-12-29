package googledrive

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestLargeFileIsReadInChunksAndSurvivesADrop(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	content := largeContent()
	put(t, drive.open(t), "01 A/001.mp4", content)
	drive.interruptRead = func(read int) *reply {
		if read == 2 {
			return &reply{isCut: true}
		}
		return nil
	}
	shelf := drive.open(t)
	var into bytes.Buffer
	var received int64
	err := shelf.Get(t.Context(), archive.Download{
		FileID: shelf.Files()[0].ID, SizeBytes: int64(len(content)), Into: &into,
		OnReceived: func(delta int64) { received += delta },
	})
	if err != nil || !bytes.Equal(into.Bytes(), content) || received != int64(len(content)) {
		t.Fatalf("Get = %v with %d bytes, reported %d; want the %d bytes sent", err, into.Len(), received, len(content))
	}
	want := []string{"bytes=0-8388607", "bytes=8388608-16777215", "bytes=8388608-16777215", "bytes=16777216-20971519"}
	if diff := cmp.Diff(want, drive.readRanges); diff != "" {
		t.Errorf("ranges asked for (-want +got):\n%s", diff)
	}
}

func TestFileThatCannotBeReadIsNamed(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		refusal reply
		want    error
	}{
		"gone":    {reply{status: http.StatusNotFound, body: `{}`}, archive.ErrGoneFromDrive},
		"flagged": {reply{status: http.StatusForbidden, body: `{"error":{"errors":[{"reason":"cannotDownloadAbusiveFile"}]}}`}, archive.ErrFlaggedByDrive},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			drive := newTestDrive(t)
			put(t, drive.open(t), "01 A/001.mp4", []byte("video"))
			drive.interruptRead = func(int) *reply { return &testCase.refusal }
			shelf := drive.open(t)
			err := shelf.Get(t.Context(), archive.Download{FileID: shelf.Files()[0].ID, SizeBytes: 5, Into: io.Discard, OnReceived: func(int64) {}})
			if !errors.Is(err, testCase.want) || len(drive.waits) != 0 {
				t.Errorf("Get = %v after %d waits, want %v at once", err, len(drive.waits), testCase.want)
			}
		})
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

func TestCourseIDCannotWidenTheSearch(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	_, _ = NewCourseVault(drive.client).Open(t.Context(), archive.CatalogCourse{ID: "x' } or name != '"})
	if want := `value='x\' } or name != \''`; !strings.Contains(drive.lastQuery, want) {
		t.Errorf("query = %s, want it to contain %s", drive.lastQuery, want)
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

func TestCatalogMadeByAnotherAppMeanwhileIsFound(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	mine, theirs := drive.open(t), drive.open(t)
	if err := theirs.WriteCatalog(t.Context(), []byte("theirs")); err != nil {
		t.Fatalf("WriteCatalog: %v", err)
	}
	if raw, found, err := mine.ReadCatalog(t.Context()); string(raw) != "theirs" || !found || err != nil {
		t.Fatalf("ReadCatalog = %q, %t, %v; want the other app's catalog", raw, found, err)
	}
	if err := mine.WriteCatalog(t.Context(), []byte("both")); err != nil {
		t.Fatalf("WriteCatalog: %v", err)
	}
	if stored := drive.named("studio.json"); len(stored) != 1 || string(stored[0].content) != "both" {
		t.Errorf("Drive holds %d catalogs, want the one file rewritten", len(stored))
	}
}

func TestCoursesAreListedByTheirCatalog(t *testing.T) {
	t.Parallel()
	drive := newTestDrive(t)
	put(t, drive.open(t), "01 A/001.mp4", []byte("never finished"))
	vault := NewCourseVault(drive.client)
	want := []string{"course1", "course2", "course3"}
	for _, courseID := range append(want, "course2") {
		shelf := &courseShelf{files: drive.client, course: archive.CatalogCourse{ID: courseID, Dir: courseID}, folders: map[string]string{}}
		if err := shelf.WriteCatalog(t.Context(), []byte("{}")); err != nil {
			t.Fatalf("WriteCatalog: %v", err)
		}
	}
	listed, err := vault.Courses(t.Context())
	if diff := cmp.Diff(want, listed); err != nil || diff != "" {
		t.Errorf("Courses: %v (-want +got):\n%s", err, diff)
	}
}
