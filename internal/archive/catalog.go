package archive

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

const CatalogFormat = 1

var (
	ErrUnreadableCatalog = errors.New("the course's studio.json on Drive cannot be read")
	ErrSeveralCatalogs   = errors.New("the course has more than one studio.json on Drive; keep one and move the others to the trash")
	ErrNewerCatalog      = errors.New("the course was sent to Drive by a newer version of the app")
)

type Catalog struct {
	Format     int           `json:"format"`
	ArchivedAt time.Time     `json:"archivedAt"`
	Course     CatalogCourse `json:"course"`
	Files      []CatalogFile `json:"files"`
}

type CatalogCourse struct {
	ID    string `json:"id"`
	Dir   string `json:"dir"`
	Title string `json:"title"`
}

type CatalogFile struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	MD5       string `json:"md5"`
}

type StoredFile struct {
	ID        string
	PathKey   string
	SizeBytes int64
	MD5       string
}

func PathKey(filePath string) string {
	sum := sha256.Sum256([]byte(filePath))
	return hex.EncodeToString(sum[:])
}

func (catalog Catalog) Encode() ([]byte, error) {
	raw, err := json.Marshal(catalog)
	if err != nil {
		return nil, fmt.Errorf("encode the catalog of %s: %w", catalog.Course.Dir, err)
	}
	return raw, nil
}

func DecodeCatalog(raw []byte) (Catalog, error) {
	var version struct {
		Format int `json:"format"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return Catalog{}, fmt.Errorf("%w: %w", ErrUnreadableCatalog, err)
	}
	if version.Format > CatalogFormat {
		return Catalog{}, ErrNewerCatalog
	}
	if version.Format != CatalogFormat {
		return Catalog{}, fmt.Errorf("%w: unknown format %d", ErrUnreadableCatalog, version.Format)
	}
	var catalog Catalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return Catalog{}, fmt.Errorf("%w: %w", ErrUnreadableCatalog, err)
	}
	for _, file := range catalog.Files {
		if !fs.ValidPath(file.Path) {
			return Catalog{}, fmt.Errorf("%w: invalid path %q", ErrUnreadableCatalog, file.Path)
		}
	}
	return catalog, nil
}

func (catalog Catalog) WithChapter(chapter string, files []CatalogFile, at time.Time) Catalog {
	kept := catalog.without(func(file CatalogFile) bool { return coursefiles.ChapterOf(file.Path) == chapter })
	kept.Files = append(kept.Files, files...)
	slices.SortFunc(kept.Files, func(a, b CatalogFile) int { return cmp.Compare(a.Path, b.Path) })
	kept.ArchivedAt = at
	return kept
}

func (catalog Catalog) Verified(stored []StoredFile) Catalog {
	onDrive := catalog.locate(stored)
	broken := map[string]bool{}
	for _, file := range catalog.Files {
		found, isStored := onDrive[PathKey(file.Path)]
		if !isStored || found.SizeBytes != file.SizeBytes || found.MD5 != file.MD5 {
			broken[coursefiles.ChapterOf(file.Path)] = true
		}
	}
	return catalog.without(func(file CatalogFile) bool { return broken[coursefiles.ChapterOf(file.Path)] })
}

func (catalog Catalog) Chapters() []string {
	var chapters []string
	for _, file := range catalog.Files {
		chapter := coursefiles.ChapterOf(file.Path)
		if chapter != "" && !slices.Contains(chapters, chapter) {
			chapters = append(chapters, chapter)
		}
	}
	return chapters
}

func (catalog Catalog) locate(stored []StoredFile) map[string]StoredFile {
	recorded := make(map[string]string, len(catalog.Files))
	for _, file := range catalog.Files {
		recorded[PathKey(file.Path)] = file.MD5
	}
	located := make(map[string]StoredFile, len(stored))
	for _, file := range stored {
		earlier, isDuplicate := located[file.PathKey]
		if isDuplicate && earlier.MD5 == recorded[file.PathKey] {
			continue
		}
		located[file.PathKey] = file
	}
	return located
}

func (catalog Catalog) without(isDropped func(file CatalogFile) bool) Catalog {
	catalog.Files = slices.DeleteFunc(slices.Clone(catalog.Files), isDropped)
	return catalog
}
