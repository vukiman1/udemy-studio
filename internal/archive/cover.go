package archive

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"

	"github.com/vukiman1/udemy-studio/internal/library"
)

// maxCoverBytes keeps a wrong file on Drive from filling the memory; covers are well under 1 MB.
const maxCoverBytes = 10 << 20

var ErrNoCover = errors.New("the course has no cover on Drive")

func (catalog Catalog) cover() (CatalogFile, bool) {
	index := slices.IndexFunc(catalog.Files, func(file CatalogFile) bool { return file.Path == library.CoverFileName })
	if index < 0 || catalog.Files[index].SizeBytes > maxCoverBytes {
		return CatalogFile{}, false
	}
	return catalog.Files[index], true
}

// Cover gives the cover of a course on Drive. Removing chapters leaves it in the course's folder; a machine that never
// had the course fetches it from Drive once and keeps it in memory.
func (service *Service) Cover(ctx context.Context, courseID string) ([]byte, error) {
	email, err := service.email(ctx)
	if err != nil {
		return nil, err
	}
	catalogs, err := service.deps.Store.Archived(ctx, email)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(catalogs, func(catalog Catalog) bool { return catalog.Course.ID == courseID })
	if index < 0 {
		return nil, ErrNoCover
	}
	catalog := catalogs[index]
	recorded, hasCover := catalog.cover()
	if !hasCover {
		return nil, ErrNoCover
	}
	if content, err := fs.ReadFile(service.deps.Files, path.Join(catalog.Course.Dir, library.CoverFileName)); err == nil {
		return content, nil
	}
	service.coverMutex.Lock()
	defer service.coverMutex.Unlock()
	if content, isKept := service.covers[recorded.MD5]; isKept {
		return content, nil
	}
	content, err := service.fetchCover(ctx, catalog, recorded)
	if err != nil {
		return nil, err
	}
	service.covers[recorded.MD5] = content
	return content, nil
}

func (service *Service) fetchCover(ctx context.Context, catalog Catalog, recorded CatalogFile) ([]byte, error) {
	shelf, err := service.deps.Vault.Open(ctx, catalog.Course)
	if err != nil {
		return nil, err
	}
	onDrive := catalog.locate(shelf.Files())
	if !recorded.isIntactIn(onDrive) {
		return nil, ErrNoCover
	}
	var content bytes.Buffer
	stored := onDrive[PathKey(recorded.Path)]
	if err := shelf.Get(ctx, Download{FileID: stored.ID, SizeBytes: stored.SizeBytes, Into: &content, OnReceived: func(int64) {}}); err != nil {
		return nil, fmt.Errorf("fetch the cover of %s: %w", catalog.Course.Dir, err)
	}
	//nolint:gosec // reason: compared with the MD5 that Drive reports
	if sum := md5.Sum(content.Bytes()); hex.EncodeToString(sum[:]) != recorded.MD5 {
		return nil, fmt.Errorf("fetch the cover of %s: it was damaged on the way", catalog.Course.Dir)
	}
	return content.Bytes(), nil
}
