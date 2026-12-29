package archive

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/library"
)

func TestOnlyWholeChaptersMissingHereAreOffered(t *testing.T) {
	t.Parallel()
	catalog := Catalog{Files: []CatalogFile{
		{Path: "cover.jpg", SizeBytes: 1, MD5: "cover"},
		{Path: "01 - Here/001.mp4", SizeBytes: 10, MD5: "a"},
		{Path: "02 - Away/002.mp4", SizeBytes: 20, MD5: "b"},
		{Path: "02 - Away/002.srt", SizeBytes: 2, MD5: "c"},
		{Path: "03 - Broken/003.mp4", SizeBytes: 30, MD5: "d"},
		{Path: "03 - Broken/004.mp4", SizeBytes: 40, MD5: "e"},
	}}
	stored := []StoredFile{
		{PathKey: PathKey("01 - Here/001.mp4"), SizeBytes: 10, MD5: "a"},
		{PathKey: PathKey("02 - Away/002.mp4"), SizeBytes: 20, MD5: "b"},
		{PathKey: PathKey("02 - Away/002.srt"), SizeBytes: 2, MD5: "c"},
		{PathKey: PathKey("03 - Broken/003.mp4"), SizeBytes: 30, MD5: "d"},
	}
	offered := Downloadable(catalog, stored, nil, func(chapter string) bool { return chapter == "01 - Here" })
	want := []DownloadChapter{
		{Dir: "02 - Away", Files: 2, SizeBytes: 22, PendingBytes: 22},
		{Dir: "03 - Broken", Files: 2, SizeBytes: 70, PendingBytes: 70, MissingFiles: 1},
	}
	if diff := cmp.Diff(want, offered); diff != "" {
		t.Fatalf("offered chapters (-want +got):\n%s", diff)
	}
	if total, err := SelectDownloads(offered, []string{"02 - Away"}); total != 22 || err != nil {
		t.Errorf("SelectDownloads = %d, %v; want 22 bytes", total, err)
	}
	for wanted, chapters := range map[error][]string{
		ErrNoChapters:        nil,
		ErrUnknownChapter:    {"01 - Here"},
		ErrIncompleteOnDrive: {"02 - Away", "03 - Broken"},
	} {
		if _, err := SelectDownloads(offered, chapters); !errors.Is(err, wanted) {
			t.Errorf("SelectDownloads(%v) = %v, want %v", chapters, err, wanted)
		}
	}
}

func TestCourseFolderNamedByDriveMustBeItsOwn(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"", ".", "..", "../go", "a/b", ".hidden"} {
		if err := (Catalog{Course: CatalogCourse{Dir: dir}}).checkCourse(library.CourseID(dir)); !errors.Is(err, ErrUnreadableCatalog) {
			t.Errorf("checkCourse with folder %q = %v, want ErrUnreadableCatalog", dir, err)
		}
	}
	catalog := Catalog{Course: CatalogCourse{Dir: "go"}}
	if err := catalog.checkCourse(library.CourseID("rust")); !errors.Is(err, ErrUnreadableCatalog) {
		t.Errorf("checkCourse for another course = %v, want ErrUnreadableCatalog", err)
	}
	if err := catalog.checkCourse(library.CourseID("go")); err != nil {
		t.Errorf("checkCourse for its own folder = %v", err)
	}
}
