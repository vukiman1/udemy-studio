package archive_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

const (
	plentyOfSpace = 1 << 40
	reservedBytes = 1 << 30
)

type downloadBench struct {
	*bench
	dir      string
	courseID string
	original map[string]string
	local    *flakyDisk
}

type flakyDisk struct {
	*os.Root
	openError    func(name string) error
	beforeRename func(oldName, newName string)
}

func (disk *flakyDisk) Rename(oldName, newName string) error {
	if disk.beforeRename != nil {
		disk.beforeRename(oldName, newName)
	}
	return disk.Root.Rename(oldName, newName)
}

func (disk *flakyDisk) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	if disk.openError != nil {
		if err := disk.openError(name); err != nil {
			return nil, err
		}
	}
	return disk.Root.OpenFile(name, flag, perm)
}

func newDownloadBench(t *testing.T) *downloadBench {
	t.Helper()
	bench := &downloadBench{bench: newBench(t), dir: t.TempDir()}
	bench.localFree = plentyOfSpace
	for path, file := range bench.media {
		bench.write(t, path, string(file.Data))
	}
	bench.write(t, "go/cover.jpg", "cover")
	bench.write(t, "go/"+intro+"/thumbnails/7.jpg", "sprite")
	bench.write(t, "go/"+intro+"/004 - Empty.txt", "")
	root, err := os.OpenRoot(bench.dir)
	if err != nil {
		t.Fatalf("open the library: %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })
	bench.local = &flakyDisk{Root: root}
	bench.serve(t, root.FS(), bench.local)
	bench.original = bench.files(t)
	bench.courseID = bench.bench.courseID(t, "go")
	return bench
}

func newArchivedBench(t *testing.T, removed ...string) *downloadBench {
	t.Helper()
	bench := newDownloadBench(t)
	bench.work(t)
	if run := bench.send(t, "go", intro, deep); run.State != archive.StateDone {
		t.Fatalf("sending first: %+v", run)
	}
	for _, path := range removed {
		bench.remove(t, path)
	}
	return bench
}

func (bench *downloadBench) write(t *testing.T, path, content string) {
	t.Helper()
	full := filepath.Join(bench.dir, path)
	if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o750), os.WriteFile(full, []byte(content), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func (bench *downloadBench) remove(t *testing.T, path string) {
	t.Helper()
	if err := errors.Join(os.RemoveAll(filepath.Join(bench.dir, path)), bench.catalog.Rescan()); err != nil {
		t.Fatal(err)
	}
}

func (bench *downloadBench) files(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(bench.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path) //nolint:gosec // reason: a path under the test's own folder
		found[strings.TrimPrefix(path, bench.dir+"/")] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (bench *downloadBench) startDownload(t *testing.T, chapters ...string) {
	t.Helper()
	if _, err := bench.service.StartDownload(t.Context(), bench.courseID, chapters); err != nil {
		t.Fatalf("StartDownload: %v", err)
	}
}

func (bench *downloadBench) download(t *testing.T, chapters ...string) archive.Run {
	t.Helper()
	bench.startDownload(t, chapters...)
	return bench.await(t, bench.courseID)
}

func (bench *downloadBench) hasChapter(t *testing.T, chapter string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(bench.dir, "go", chapter))
	return err == nil
}

func TestDownloadedChapterIsTheSameAsTheOneSent(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro)
	run := bench.download(t, intro)
	if run.State != archive.StateDone || run.Direction != archive.DirectionDownload || run.SentFiles != run.TotalFiles || run.SentBytes != run.TotalBytes {
		t.Fatalf("run = %+v, want every file downloaded", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"chapter", "download"}, bench.refreshed); diff != "" {
		t.Errorf("refreshes (-want +got):\n%s", diff)
	}
	plan, err := bench.service.Plan(t.Context(), bench.courseID)
	if err != nil || len(plan.Downloads) != 0 {
		t.Fatalf("Plan = %+v, %v; want nothing left to download", plan, err)
	}
	for _, chapter := range plan.Chapters {
		if !chapter.IsArchived || chapter.HasChanges || chapter.PendingBytes != 0 {
			t.Errorf("chapter = %+v, want it on Drive and unchanged", chapter)
		}
	}
}

func TestChapterStaysHiddenUntilItIsComplete(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro, "go/"+deep)
	reached := make(chan struct{})
	bench.vault.BeforeGet(func(ctx context.Context, path string) error {
		if strings.HasSuffix(path, "B.mp4") {
			close(reached)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	})
	bench.startDownload(t, deep, intro)
	<-reached
	if err := bench.service.Cancel(bench.courseID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if run := bench.await(t, bench.courseID); run.State != archive.StateCancelled {
		t.Fatalf("run = %+v, want it cancelled", run)
	}
	if bench.hasChapter(t, intro) {
		t.Fatal("the unfinished chapter is in the library")
	}
	bench.vault.BeforeGet(nil)
	remaining := []string{intro}
	if !bench.hasChapter(t, deep) {
		remaining = append(remaining, deep)
	}
	if run := bench.download(t, remaining...); run.State != archive.StateDone {
		t.Fatalf("second run = %+v, want it done", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestResumedDownloadFetchesOnlyWhatIsLeft(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro)
	bench.write(t, "go/.from-drive/"+intro+"/001 - A.mp4", "video a")
	bench.write(t, "go/.from-drive/"+intro+"/002 - B.mp4", "vid")
	bench.write(t, "go/.from-drive/"+intro+"/009 - Gone.mp4", "not in the catalog any more")
	if run := bench.download(t, intro); run.State != archive.StateDone || run.SkippedFiles != 1 || run.SentFiles != run.TotalFiles-1 {
		t.Fatalf("run = %+v, want only the finished file skipped", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestFilesAlreadyHereAreNeverReplaced(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro)
	const newerManifest = `{"format":1,"title":"Newer","lectures":[]}`
	bench.write(t, "go/.course.json", newerManifest)
	bench.vault.BeforeGet(func(context.Context, string) error {
		bench.write(t, "go/"+intro+"/001 - A.mp4", "from Udemy")
		return nil
	})
	run := bench.download(t, intro)
	if run.State != archive.StateFailed || !strings.Contains(run.Failure, archive.ErrChapterAppeared.Error()) {
		t.Fatalf("run = %+v, want it stopped by the chapter that appeared", run)
	}
	files := bench.files(t)
	if files["go/.course.json"] != newerManifest || files["go/"+intro+"/001 - A.mp4"] != "from Udemy" {
		t.Errorf("files that were here changed: %v", files)
	}
	if _, found := files["go/"+intro+"/002 - B.mp4"]; found {
		t.Error("a file from Drive was mixed into the chapter that appeared")
	}
}

func TestDamagedFileNeverReachesTheLibrary(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		damagedReads int
		wantState    archive.State
	}{
		"damaged once":  {1, archive.StateDone},
		"damaged twice": {2, archive.StateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := newArchivedBench(t, "go/"+deep)
			reads := 0
			bench.vault.AlterGet(func(_, content string) string {
				reads++
				if reads <= testCase.damagedReads {
					return strings.ToUpper(content)
				}
				return content
			})
			run := bench.download(t, deep)
			if run.State != testCase.wantState || bench.hasChapter(t, deep) != (testCase.wantState == archive.StateDone) {
				t.Fatalf("run = %+v, chapter here: %t", run, bench.hasChapter(t, deep))
			}
			if run.State == archive.StateFailed && !strings.Contains(run.Failure, "003 - C.mp4") {
				t.Errorf("failure = %q, want the file named", run.Failure)
			}
		})
	}
}

func TestFullDiskLeavesNoHalfChapter(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro)
	bench.local.openError = func(name string) error {
		if strings.HasSuffix(name, "B.mp4") {
			return syscall.ENOSPC
		}
		return nil
	}
	run := bench.download(t, intro)
	if run.State != archive.StateFailed || !strings.Contains(run.Failure, syscall.ENOSPC.Error()) || bench.hasChapter(t, intro) {
		t.Errorf("run = %+v, chapter here: %t; want a failure and no chapter", run, bench.hasChapter(t, intro))
	}
}

func TestOutageBetweenChaptersIsWaitedOut(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro, "go/"+deep)
	isDown := true
	bench.vault.BeforeGet(func(_ context.Context, path string) error {
		if strings.HasPrefix(path, deep) && isDown {
			isDown = false
			return googleaccount.ErrUnreachable
		}
		return nil
	})
	if run := bench.download(t, intro, deep); run.State != archive.StateDone || run.Failure != "" {
		t.Fatalf("run = %+v, want it done", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestNamesThatCollideOnThisDiskStopTheChapter(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+deep)
	bench.write(t, "probe/a", "")
	if _, err := os.Stat(filepath.Join(bench.dir, "probe/A")); err != nil {
		t.Skip("this disk tells upper and lower case apart")
	}
	catalog, err := archive.DecodeCatalog([]byte(bench.vault.Catalog(bench.courseID)))
	if err != nil {
		t.Fatal(err)
	}
	catalog.Files = append(catalog.Files, bench.vault.Add(bench.courseID, deep+"/003 - c.mp4", "other c"))
	raw, err := catalog.Encode()
	if err != nil {
		t.Fatal(err)
	}
	bench.vault.SetCatalog(bench.courseID, string(raw))
	if run := bench.download(t, deep); run.State != archive.StateFailed || bench.hasChapter(t, deep) {
		t.Errorf("run = %+v, chapter here: %t; want a failure and no chapter", run, bench.hasChapter(t, deep))
	}
}

func TestCourseGoneFromThisMachineComesBack(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go")
	bench.vault.BeforeGet(func(_ context.Context, path string) error {
		_, err := os.Stat(filepath.Join(bench.dir, "go/.course.json"))
		if strings.Contains(path, "/") && err != nil {
			t.Errorf("%s was fetched before the manifest was in place", path)
		}
		return nil
	})
	if run := bench.download(t, intro, deep); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
	if bench.bench.courseID(t, "go") != bench.courseID {
		t.Error("the course came back under another id")
	}
}

func TestDownloadIsRefusedWhenItCannotSucceed(t *testing.T) {
	t.Parallel()
	bench := newDownloadBench(t)
	unknown := func(ctx context.Context, courseID string, chapter string) error {
		_, err := bench.service.StartDownload(ctx, courseID, []string{chapter})
		return err
	}
	if err := unknown(t.Context(), "no-such-course", intro); !errors.Is(err, archive.ErrCourseNotFound) {
		t.Errorf("unknown course: %v", err)
	}
	bench.work(t)
	bench.send(t, "go", intro, deep)
	if err := unknown(t.Context(), bench.courseID, intro); !errors.Is(err, archive.ErrUnknownChapter) {
		t.Errorf("chapter already here: %v", err)
	}
	bench.remove(t, "go/"+intro)
	bench.localFree = 5
	if err := unknown(t.Context(), bench.courseID, intro); !errors.Is(err, archive.ErrLocalDiskFull) {
		t.Errorf("full disk: %v", err)
	}
	bench.localFree = plentyOfSpace
	bench.busy = "it is being compressed"
	if err := unknown(t.Context(), bench.courseID, intro); !errors.Is(err, archive.ErrCourseBusy) {
		t.Errorf("busy course: %v", err)
	}
	bench.busy = ""
	bench.vault.Lose(intro + "/002 - B.mp4")
	if err := unknown(t.Context(), bench.courseID, intro); !errors.Is(err, archive.ErrIncompleteOnDrive) {
		t.Errorf("file lost on Drive: %v", err)
	}
}

func TestDownloadDoesNotWaitForAnUploadOfAnotherCourse(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro)
	release := make(chan struct{})
	bench.vault.BeforePut(func(ctx context.Context, _ string) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return ctx.Err()
	})
	uploading := bench.start(t, "rust", intro)
	if run := bench.download(t, intro); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done while the upload goes on", run)
	}
	if run := bench.run(uploading); !run.State.IsActive() {
		t.Errorf("the upload = %+v, want it still going", run)
	}
	if _, err := bench.service.StartDownload(t.Context(), uploading, []string{intro}); err == nil {
		t.Error("a course being sent was accepted for download")
	}
	close(release)
	bench.await(t, uploading)
	if leftovers := slices.Collect(maps.Keys(bench.files(t))); slices.ContainsFunc(leftovers, func(path string) bool { return strings.Contains(path, ".from-drive") }) {
		t.Errorf("staging was left behind: %v", leftovers)
	}
}

func TestSharedFileThatAppearsIsNotTakenForTheOneOnDrive(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro, "go/cover.jpg")
	bench.vault.BeforeGet(func(_ context.Context, path string) error {
		if path == "cover.jpg" {
			bench.write(t, "go/cover.jpg", "COVER")
		}
		return nil
	})
	if run := bench.download(t, intro); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done", run)
	}
	plan, err := bench.service.Plan(t.Context(), bench.courseID)
	if err != nil || plan.SharedPending != int64(len("COVER")) || bench.files(t)["go/cover.jpg"] != "COVER" {
		t.Errorf("Plan = %+v, %v; want the cover from here kept and still to be sent", plan, err)
	}
}

func TestStagedFilesNeedNoSpaceAgain(t *testing.T) {
	t.Parallel()
	const videoBytes = 7
	bench := newArchivedBench(t, "go/"+intro)
	bench.write(t, "go/.from-drive/"+intro+"/001 - A.mp4", "video a")
	bench.write(t, "go/.from-drive/"+intro+"/002 - B.mp4", "vid")
	bench.localFree = reservedBytes + 2*videoBytes
	plan, err := bench.service.Plan(t.Context(), bench.courseID)
	if want := int64(videoBytes - len("vid") + len("sprite")); err != nil || plan.Downloads[0].PendingBytes != want {
		t.Fatalf("Plan = %+v, %v; want %d bytes left", plan.Downloads, err, want)
	}
	if run := bench.download(t, intro); run.State != archive.StateDone {
		t.Errorf("run = %+v, want it to fit", run)
	}
}

func TestEmptyChapterFolderDoesNotBlockTheDownload(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro)
	if err := os.Mkdir(filepath.Join(bench.dir, "go", intro), 0o750); err != nil {
		t.Fatal(err)
	}
	if run := bench.download(t, intro); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestAccountIsCheckedBeforeAnythingIsWritten(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go")
	reached, release := make(chan struct{}, 10), make(chan struct{})
	bench.vault.BeforeGet(func(context.Context, string) error {
		reached <- struct{}{}
		<-release
		return nil
	})
	rust := bench.bench.courseID(t, "rust")
	bench.send(t, "rust", intro)
	bench.remove(t, "rust")
	if _, err := bench.service.StartDownload(t.Context(), rust, []string{intro}); err != nil {
		t.Fatal(err)
	}
	<-reached
	bench.startDownload(t, intro)
	bench.account.Switch("someone-else@example.com")
	close(release)
	if run := bench.await(t, bench.courseID); run.State != archive.StateFailed || !strings.Contains(run.Failure, archive.ErrAccountChanged.Error()) {
		t.Fatalf("run = %+v, want it stopped by the other account", run)
	}
	if _, err := os.Stat(filepath.Join(bench.dir, "go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the course folder was written for the wrong account: %v", err)
	}
}

func TestLinkInPlaceOfASharedFileIsKept(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t, "go/"+intro, "go/cover.jpg")
	link := filepath.Join(bench.dir, "go", "cover.jpg")
	if err := os.Symlink("elsewhere.jpg", link); err != nil {
		t.Fatal(err)
	}
	if run := bench.download(t, intro); run.State != archive.StateDone || run.FinishedChapters != 1 {
		t.Fatalf("run = %+v, want one finished chapter", run)
	}
	if target, err := os.Readlink(link); err != nil || target != "elsewhere.jpg" {
		t.Errorf("the link is now %q, %v", target, err)
	}
}

func TestCourseFolderRemovedByHandCanBeDownloadedBeforeARescan(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	if err := os.RemoveAll(filepath.Join(bench.dir, "go")); err != nil {
		t.Fatal(err)
	}
	if run := bench.download(t, intro, deep); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}
