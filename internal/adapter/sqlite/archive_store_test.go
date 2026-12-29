package sqlite

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/archive"
)

func TestArchiveStateIsKeptPerAccount(t *testing.T) {
	t.Parallel()
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewArchiveStore(database)
	catalog := archive.Catalog{
		Format:     archive.CatalogFormat,
		ArchivedAt: time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC),
		Course:     archive.CatalogCourse{ID: "go", Dir: "go-course", Title: "Go"},
		Files:      []archive.CatalogFile{{Path: "01 A/001.mp4", SizeBytes: 5, MD5: "a1"}},
	}
	if err := store.SaveArchived(t.Context(), "a@example.com", catalog); err != nil {
		t.Fatalf("SaveArchived: %v", err)
	}
	if others, err := store.Archived(t.Context(), "b@example.com"); len(others) != 0 || err != nil {
		t.Errorf("another account sees %v, %v", others, err)
	}
	mine, err := store.Archived(t.Context(), "a@example.com")
	if diff := cmp.Diff([]archive.Catalog{catalog}, mine); diff != "" || err != nil {
		t.Errorf("Archived: %v (-want +got):\n%s", err, diff)
	}
	if err := store.ForgetArchived(t.Context(), "a@example.com", "go"); err != nil {
		t.Fatalf("ForgetArchived: %v", err)
	}
	if left, err := store.Archived(t.Context(), "a@example.com"); len(left) != 0 || err != nil {
		t.Errorf("after forgetting: %v, %v", left, err)
	}
}

func TestChecksumKeepsTheExactModificationTime(t *testing.T) {
	t.Parallel()
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewArchiveStore(database)
	checksum := archive.Checksum{SizeBytes: 5, ModifiedAt: time.Date(2026, 12, 29, 7, 0, 0, 123456789, time.UTC), MD5: "a1"}
	for _, md5 := range []string{"old", checksum.MD5} {
		saved := checksum
		saved.MD5 = md5
		if err := store.SaveChecksum(t.Context(), "go", "01 A/001.mp4", saved); err != nil {
			t.Fatalf("SaveChecksum: %v", err)
		}
	}
	checksums, err := store.Checksums(t.Context(), "go")
	if diff := cmp.Diff(map[string]archive.Checksum{"01 A/001.mp4": checksum}, checksums); diff != "" || err != nil {
		t.Errorf("Checksums: %v (-want +got):\n%s", err, diff)
	}
}
