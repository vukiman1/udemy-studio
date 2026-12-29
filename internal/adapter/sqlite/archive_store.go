package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/archive"
)

type ArchiveStore struct {
	queries *gen.Queries
}

func NewArchiveStore(database *sql.DB) *ArchiveStore {
	return &ArchiveStore{queries: gen.New(database)}
}

func (store *ArchiveStore) Archived(ctx context.Context, email string) ([]archive.Catalog, error) {
	rows, err := store.queries.ListArchivedCourses(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("list the courses on Drive: %w", err)
	}
	catalogs := make([]archive.Catalog, 0, len(rows))
	for _, raw := range rows {
		var catalog archive.Catalog
		if err := json.Unmarshal([]byte(raw), &catalog); err != nil {
			return nil, fmt.Errorf("decode a course on Drive: %w", err)
		}
		catalogs = append(catalogs, catalog)
	}
	return catalogs, nil
}

func (store *ArchiveStore) SaveArchived(ctx context.Context, email string, catalog archive.Catalog) error {
	raw, err := catalog.Encode()
	if err != nil {
		return err
	}
	if err := store.queries.SaveArchivedCourse(ctx, gen.SaveArchivedCourseParams{AccountEmail: email, CourseID: catalog.Course.ID, Catalog: string(raw)}); err != nil {
		return fmt.Errorf("save the course on Drive %s: %w", catalog.Course.Dir, err)
	}
	return nil
}

func (store *ArchiveStore) ForgetArchived(ctx context.Context, email, courseID string) error {
	if err := store.queries.DeleteArchivedCourse(ctx, gen.DeleteArchivedCourseParams{AccountEmail: email, CourseID: courseID}); err != nil {
		return fmt.Errorf("forget the course on Drive %s: %w", courseID, err)
	}
	return nil
}

func (store *ArchiveStore) Checksums(ctx context.Context, courseID string) (map[string]archive.Checksum, error) {
	rows, err := store.queries.ListFileChecksums(ctx, courseID)
	if err != nil {
		return nil, fmt.Errorf("list the file checksums of %s: %w", courseID, err)
	}
	checksums := make(map[string]archive.Checksum, len(rows))
	for _, row := range rows {
		checksums[row.Path] = archive.Checksum{SizeBytes: row.SizeBytes, ModifiedAt: time.Unix(0, row.ModifiedNs).UTC(), MD5: row.Md5}
	}
	return checksums, nil
}

func (store *ArchiveStore) SaveChecksum(ctx context.Context, courseID, path string, checksum archive.Checksum) error {
	err := store.queries.SaveFileChecksum(ctx, gen.SaveFileChecksumParams{
		CourseID:   courseID,
		Path:       path,
		SizeBytes:  checksum.SizeBytes,
		ModifiedNs: checksum.ModifiedAt.UnixNano(),
		Md5:        checksum.MD5,
	})
	if err != nil {
		return fmt.Errorf("save the checksum of %s: %w", path, err)
	}
	return nil
}
