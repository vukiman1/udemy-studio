package archive

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

var archivedAt = time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC)

func catalogOf(files ...CatalogFile) Catalog {
	return Catalog{
		Format:     CatalogFormat,
		ArchivedAt: archivedAt,
		Course:     CatalogCourse{ID: "go", Dir: "go-course", Title: "Go"},
		Files:      files,
	}
}

func storedOf(files ...CatalogFile) []StoredFile {
	stored := make([]StoredFile, len(files))
	for position, file := range files {
		stored[position] = StoredFile{ID: "id-" + file.Path, PathKey: PathKey(file.Path), SizeBytes: file.SizeBytes, MD5: file.MD5}
	}
	return stored
}

func TestCatalogThatCannotBeTrustedIsRefused(t *testing.T) {
	t.Parallel()
	valid, err := catalogOf(CatalogFile{Path: "01 A/001.mp4", SizeBytes: 5, MD5: "a1"}).Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if _, err := DecodeCatalog(valid); err != nil {
		t.Fatalf("a valid catalog was refused: %v", err)
	}
	cases := map[string]struct {
		raw  string
		want error
	}{
		"broken JSON":              {`{"format":1,`, ErrUnreadableCatalog},
		"no format":                {`{}`, ErrUnreadableCatalog},
		"a path outside":           {strings.Replace(string(valid), "01 A/001.mp4", "../001.mp4", 1), ErrUnreadableCatalog},
		"a hidden folder":          {strings.Replace(string(valid), "01 A/001.mp4", ".from-drive/001.mp4", 1), ErrUnreadableCatalog},
		"a newer version's format": {strings.Replace(string(valid), `"format":1`, `"format":2`, 1), ErrNewerCatalog},
	}
	for name, testCase := range cases {
		if _, err := DecodeCatalog([]byte(testCase.raw)); !errors.Is(err, testCase.want) {
			t.Errorf("%s: err = %v, want %v", name, err, testCase.want)
		}
	}
}

func TestAddingAChapterKeepsTheOthers(t *testing.T) {
	t.Parallel()
	before := catalogOf(
		CatalogFile{Path: "01 A/001.mp4", MD5: "a1"},
		CatalogFile{Path: "02 B/old.mp4", MD5: "b1"},
		CatalogFile{Path: "cover.jpg", MD5: "c1"},
	)
	later := archivedAt.Add(time.Hour)
	after := before.WithChapter("02 B", []CatalogFile{{Path: "02 B/new.mp4", MD5: "b2"}}, later)
	want := []CatalogFile{{Path: "01 A/001.mp4", MD5: "a1"}, {Path: "02 B/new.mp4", MD5: "b2"}, {Path: "cover.jpg", MD5: "c1"}}
	if diff := cmp.Diff(want, after.Files); diff != "" {
		t.Errorf("files (-want +got):\n%s", diff)
	}
	if !after.ArchivedAt.Equal(later) {
		t.Errorf("ArchivedAt = %v, want %v", after.ArchivedAt, later)
	}
	if len(before.Files) != 3 || before.Files[1].Path != "02 B/old.mp4" {
		t.Errorf("the original catalog changed: %v", before.Files)
	}
}

func TestChapterMissingAFileOnDriveIsNotArchived(t *testing.T) {
	t.Parallel()
	intact := CatalogFile{Path: "01 A/001.mp4", SizeBytes: 5, MD5: "a1"}
	first := CatalogFile{Path: "02 B/001.mp4", SizeBytes: 6, MD5: "b1"}
	second := CatalogFile{Path: "02 B/002.mp4", SizeBytes: 7, MD5: "b2"}
	altered := CatalogFile{Path: second.Path, SizeBytes: 7, MD5: "other"}
	catalog := catalogOf(intact, first, second)
	for name, stored := range map[string][]StoredFile{
		"a file is gone":        storedOf(intact, first),
		"a file has other data": storedOf(intact, first, altered),
	} {
		if diff := cmp.Diff([]CatalogFile{intact}, catalog.Verified(stored).Files); diff != "" {
			t.Errorf("%s (-want +got):\n%s", name, diff)
		}
	}
	if diff := cmp.Diff(catalog, catalog.Verified(storedOf(intact, first, altered, second))); diff != "" {
		t.Errorf("a leftover copy hid the right one (-want +got):\n%s", diff)
	}
}
