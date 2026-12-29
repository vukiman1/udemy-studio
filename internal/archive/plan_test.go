package archive

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

func TestOnlyChangedFilesAreLeftToSend(t *testing.T) {
	t.Parallel()
	savedAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	local := []coursefiles.File{
		{Path: "01 Same/001.mp4", SizeBytes: 10, ModifiedAt: savedAt},
		{Path: "02 Touched/001.mp4", SizeBytes: 20, ModifiedAt: savedAt.Add(time.Minute)},
		{Path: "03 Grown/001.mp4", SizeBytes: 30, ModifiedAt: savedAt},
		{Path: "03 Grown/001.vi.srt", SizeBytes: 3, ModifiedAt: savedAt},
		{Path: "04 Shrunk/001.mp4", SizeBytes: 40, ModifiedAt: savedAt},
		{Path: "05 New/001.mp4", SizeBytes: 50, ModifiedAt: savedAt},
		{Path: "cover.jpg", SizeBytes: 1, ModifiedAt: savedAt},
	}
	catalog := catalogOf(
		CatalogFile{Path: "01 Same/001.mp4", SizeBytes: 10, MD5: "m1"},
		CatalogFile{Path: "02 Touched/001.mp4", SizeBytes: 20, MD5: "m2"},
		CatalogFile{Path: "03 Grown/001.mp4", SizeBytes: 30, MD5: "m3"},
		CatalogFile{Path: "04 Shrunk/001.mp4", SizeBytes: 40, MD5: "m4"},
		CatalogFile{Path: "04 Shrunk/002.mp4", SizeBytes: 41, MD5: "m5"},
	)
	checksums := map[string]Checksum{
		"01 Same/001.mp4":    {SizeBytes: 10, ModifiedAt: savedAt, MD5: "m1"},
		"02 Touched/001.mp4": {SizeBytes: 20, ModifiedAt: savedAt, MD5: "m2"},
		"03 Grown/001.mp4":   {SizeBytes: 30, ModifiedAt: savedAt, MD5: "m3"},
		"04 Shrunk/001.mp4":  {SizeBytes: 40, ModifiedAt: savedAt, MD5: "m4"},
	}
	want := Plan{
		Chapters: []ChapterPlan{
			{Dir: "01 Same", Files: 1, SizeBytes: 10, IsArchived: true},
			{Dir: "02 Touched", Files: 1, SizeBytes: 20, PendingBytes: 20, IsArchived: true, HasChanges: true},
			{Dir: "03 Grown", Files: 2, SizeBytes: 33, PendingBytes: 3, IsArchived: true, HasChanges: true},
			{Dir: "04 Shrunk", Files: 1, SizeBytes: 40, IsArchived: true},
			{Dir: "05 New", Files: 1, SizeBytes: 50, PendingBytes: 50},
		},
		SharedBytes:   1,
		SharedPending: 1,
	}
	if diff := cmp.Diff(want, Compare(local, checksums, catalog, storedOf(catalog.Files...))); diff != "" {
		t.Errorf("plan (-want +got):\n%s", diff)
	}
}
