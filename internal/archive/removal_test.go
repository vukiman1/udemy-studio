package archive_test

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

const (
	videoA = intro + "/001 - A.mp4"
	videoB = intro + "/002 - B.mp4"
)

func (bench *downloadBench) removeChapters(t *testing.T, chapters ...string) (archive.Removal, error) {
	t.Helper()
	return bench.service.Remove(t.Context(), bench.courseID, chapters)
}

func (bench *downloadBench) without(prefixes ...string) map[string]string {
	kept := maps.Clone(bench.original)
	for _, prefix := range prefixes {
		maps.DeleteFunc(kept, func(path, _ string) bool { return strings.HasPrefix(path, prefix) })
	}
	return kept
}

func TestRemovedChapterCanBeDownloadedAgain(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	bench.write(t, "go/"+intro+"/.DS_Store", "finder")
	bench.write(t, "go/.from-drive/"+deep+"/003 - C.mp4", "left by a stopped download")
	removal, err := bench.removeChapters(t, intro)
	want := archive.Removal{Chapters: 1, FreedBytes: int64(len("video a") + len("video b") + len("sprite"))}
	if err != nil || removal != want {
		t.Fatalf("Remove = %+v, %v; want %+v", removal, err, want)
	}
	if diff := cmp.Diff(bench.without("go/"+intro), bench.files(t)); diff != "" {
		t.Errorf("library after the removal (-want +got):\n%s", diff)
	}
	if course, _ := bench.catalog.Current().Course(bench.courseID); len(course.Chapters) != 1 {
		t.Errorf("the library lists %d chapters, want 1", len(course.Chapters))
	}
	if _, err := bench.removeChapters(t, deep); err != nil {
		t.Fatalf("removing the last chapter: %v", err)
	}
	if _, isListed := bench.catalog.Current().Course(bench.courseID); isListed {
		t.Error("a course without chapters is still in the library")
	}
	if diff := cmp.Diff(bench.without("go/"+intro, "go/"+deep), bench.files(t)); diff != "" {
		t.Errorf("library without chapters (-want +got):\n%s", diff)
	}
	if run := bench.download(t, intro, deep); run.State != archive.StateDone {
		t.Fatalf("run = %+v, want it done", run)
	}
	if diff := cmp.Diff(bench.original, bench.files(t)); diff != "" {
		t.Errorf("library after the download (-want +got):\n%s", diff)
	}
}

func TestChapterStaysUnlessDriveHoldsAllOfIt(t *testing.T) {
	t.Parallel()
	replaceOnDrive := func(content string) func(t *testing.T, bench *downloadBench) {
		return func(_ *testing.T, bench *downloadBench) {
			bench.vault.Lose(videoB)
			bench.vault.Add(bench.courseID, videoB, content)
		}
	}
	appendToCatalog := func(t *testing.T, bench *downloadBench, file archive.CatalogFile) {
		bench.editCatalog(t, bench.courseID, func(catalog archive.Catalog) archive.Catalog {
			catalog.Files = append(catalog.Files, file)
			return catalog
		})
	}
	for name, testCase := range map[string]struct {
		prepare   func(t *testing.T, bench *downloadBench)
		wantNamed string
	}{
		"missing on Drive":       {func(_ *testing.T, bench *downloadBench) { bench.vault.Lose(videoB) }, videoB},
		"other content on Drive": {replaceOnDrive("VIDEO B"), videoB},
		"other size on Drive":    {replaceOnDrive("video b and more"), videoB},
		"missing on both sides": {func(t *testing.T, bench *downloadBench) {
			appendToCatalog(t, bench, archive.CatalogFile{Path: intro + "/005 - Lost.mp4", SizeBytes: 4, MD5: "lost"})
		}, intro + "/005 - Lost.mp4"},
		"no catalog": {func(_ *testing.T, bench *downloadBench) { bench.vault.SetCatalog(bench.courseID, "") }, intro},
		"changed here": {func(t *testing.T, bench *downloadBench) {
			bench.write(t, "go/"+videoA, "video A")
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(filepath.Join(bench.dir, "go", videoA), later, later); err != nil {
				t.Fatal(err)
			}
		}, videoA},
		"added here": {func(t *testing.T, bench *downloadBench) { bench.write(t, "go/"+intro+"/mine.txt", "my notes") }, intro + "/mine.txt"},
		"on Drive but not in the catalog": {func(t *testing.T, bench *downloadBench) {
			bench.editCatalog(t, bench.courseID, func(catalog archive.Catalog) archive.Catalog {
				catalog.Files = slices.DeleteFunc(catalog.Files, func(file archive.CatalogFile) bool { return file.Path == videoB })
				return catalog
			})
		}, videoB},
		"unfinished download":  {func(t *testing.T, bench *downloadBench) { bench.write(t, "go/"+videoA+".aria2", "control") }, videoA + ".aria2"},
		"hidden file":          {func(t *testing.T, bench *downloadBench) { bench.write(t, "go/"+intro+"/.a.partial", "half") }, intro + "/.a.partial"},
		"file in a hidden dir": {func(t *testing.T, bench *downloadBench) { bench.write(t, "go/"+intro+"/.git/HEAD", "ref") }, intro + "/.git/HEAD"},
		"link": {func(t *testing.T, bench *downloadBench) {
			if err := os.Symlink("001 - A.mp4", filepath.Join(bench.dir, "go", intro, "link.mp4")); err != nil {
				t.Fatal(err)
			}
		}, intro + "/link.mp4"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := newArchivedBench(t)
			testCase.prepare(t, bench)
			before := bench.files(t)
			removal, err := bench.removeChapters(t, deep, intro)
			if !errors.Is(err, archive.ErrNotSafeToRemove) || !strings.Contains(err.Error(), testCase.wantNamed) || removal.Chapters != 0 {
				t.Errorf("Remove = %+v, %v; want a refusal that names %s", removal, err, testCase.wantNamed)
			}
			if diff := cmp.Diff(before, bench.files(t)); diff != "" {
				t.Errorf("library (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFileWrittenDuringTheRemovalPutsTheChapterBack(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	bench.local.beforeRename = func(oldName, _ string) {
		if oldName == "go/"+intro {
			bench.write(t, "go/"+intro+"/late.txt", "written at the last moment")
		}
	}
	removal, err := bench.removeChapters(t, intro)
	if !errors.Is(err, archive.ErrNotSafeToRemove) || removal.Chapters != 0 {
		t.Fatalf("Remove = %+v, %v; want a refusal", removal, err)
	}
	want := maps.Clone(bench.original)
	want["go/"+intro+"/late.txt"] = "written at the last moment"
	if diff := cmp.Diff(want, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestPartlyFinishedRemovalSaysHowManyChaptersAreGone(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	bench.local.beforeRename = func(oldName, _ string) {
		if oldName == "go/"+deep {
			bench.write(t, "go/"+deep+"/late.txt", "written at the last moment")
		}
	}
	removal, err := bench.removeChapters(t, intro, deep)
	if !errors.Is(err, archive.ErrNotSafeToRemove) || !strings.Contains(err.Error(), "removed 1 of 2 chapters") || removal.Chapters != 1 {
		t.Errorf("Remove = %+v, %v; want one chapter gone and a refusal for the other", removal, err)
	}
	want := bench.without("go/" + intro)
	want["go/"+deep+"/late.txt"] = "written at the last moment"
	if diff := cmp.Diff(want, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestInterruptedRemovalIsSettledAtTheNextStart(t *testing.T) {
	t.Parallel()
	bench := newDownloadBench(t)
	bench.remove(t, "go/"+intro)
	if err := os.MkdirAll(filepath.Join(bench.dir, "go", intro), 0o750); err != nil {
		t.Fatal(err)
	}
	bench.write(t, "go/.removing/"+videoA, "video a")
	bench.write(t, "go/.removing/"+deep+"/003 - C.mp4", "older copy")
	bench.write(t, "go/.removed/09 - Done/009 - Z.mp4", "video z")
	want := bench.files(t)
	delete(want, "go/.removed/09 - Done/009 - Z.mp4")
	delete(want, "go/.removing/"+videoA)
	want["go/"+videoA] = "video a"
	if err := archive.SettleRemovals(bench.local.FS(), bench.local, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("SettleRemovals: %v", err)
	}
	if diff := cmp.Diff(want, bench.files(t)); diff != "" {
		t.Errorf("library (-want +got):\n%s", diff)
	}
}

func TestRemovalIsRefusedWhenItMustNotRun(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		prepare  func(t *testing.T, bench *downloadBench)
		chapters []string
		want     error
	}{
		"busy course": {func(_ *testing.T, bench *downloadBench) { bench.busy = "it is being compressed" }, []string{intro}, archive.ErrCourseBusy},
		"being sent": {func(t *testing.T, bench *downloadBench) {
			bench.write(t, "go/"+intro+"/new.txt", "new")
			bench.vault.BeforePut(waitForStop)
			bench.start(t, "go", intro)
		}, []string{intro}, archive.ErrAlreadyQueued},
		"something is starting": {func(t *testing.T, bench *downloadBench) {
			bench.gate.RLock()
			t.Cleanup(bench.gate.RUnlock)
		}, []string{intro}, archive.ErrCourseBusy},
		"no network": {func(_ *testing.T, bench *downloadBench) { bench.vault.Fail(googleaccount.ErrUnreachable) }, []string{intro}, googleaccount.ErrUnreachable},
		"signed out": {func(_ *testing.T, bench *downloadBench) { bench.account.Switch("") }, []string{intro}, googleaccount.ErrNotSignedIn},
		"other account": {func(_ *testing.T, bench *downloadBench) {
			bench.vault.OnOpen(func() { bench.account.Switch("other@example.com") })
		}, []string{intro}, archive.ErrAccountChanged},
		"no chapters":     {func(*testing.T, *downloadBench) {}, nil, archive.ErrNoChapters},
		"unknown chapter": {func(*testing.T, *downloadBench) {}, []string{"../rust"}, archive.ErrUnknownChapter},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := newArchivedBench(t)
			testCase.prepare(t, bench)
			before := bench.files(t)
			if _, err := bench.removeChapters(t, testCase.chapters...); !errors.Is(err, testCase.want) {
				t.Errorf("Remove = %v, want %v", err, testCase.want)
			}
			if diff := cmp.Diff(before, bench.files(t)); diff != "" {
				t.Errorf("library (-want +got):\n%s", diff)
			}
		})
	}
}

func waitForStop(ctx context.Context, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestTransferCannotStartInTheMiddleOfARemoval(t *testing.T) {
	t.Parallel()
	bench := newArchivedBench(t)
	var startErr error
	bench.local.beforeRename = func(string, string) {
		_, startErr = bench.service.Start(t.Context(), bench.courseID, []string{deep})
	}
	if _, err := bench.removeChapters(t, intro); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !errors.Is(startErr, archive.ErrCourseBusy) {
		t.Errorf("Start during the removal = %v, want %v", startErr, archive.ErrCourseBusy)
	}
	bench.local.beforeRename = nil
	if run := bench.send(t, "go", deep); run.State != archive.StateDone {
		t.Errorf("run after the removal = %+v, want it done", run)
	}
}
