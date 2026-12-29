package googledrive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sync"

	"github.com/vukiman1/udemy-studio/internal/archive"
)

const (
	catalogFileName = "studio.json"

	courseLabel  = "course"
	folderLabel  = "folder"
	fileLabel    = "file"
	catalogLabel = "catalog"

	courseKey = "course"
	pathKey   = "path"
)

type CourseVault struct {
	files *Files
}

func NewCourseVault(files *Files) *CourseVault {
	return &CourseVault{files: files}
}

type courseShelf struct {
	files      *Files
	course     archive.CatalogCourse
	stored     []archive.StoredFile
	catalogIDs []string

	writtenCatalogID string

	mutex   sync.Mutex
	folders map[string]string
}

func (vault *CourseVault) Courses(ctx context.Context) ([]string, error) {
	catalogs, err := vault.files.search(ctx, map[string]string{labelKey: catalogLabel})
	if err != nil {
		return nil, err
	}
	var courseIDs []string
	for _, catalog := range catalogs {
		if courseID := catalog.AppProperties[courseKey]; !slices.Contains(courseIDs, courseID) {
			courseIDs = append(courseIDs, courseID)
		}
	}
	return courseIDs, nil
}

func (vault *CourseVault) Open(ctx context.Context, course archive.CatalogCourse) (archive.Shelf, error) {
	found, err := vault.files.search(ctx, map[string]string{courseKey: course.ID})
	if err != nil {
		return nil, err
	}
	shelf := &courseShelf{files: vault.files, course: course, folders: map[string]string{}}
	for _, entry := range found {
		switch entry.AppProperties[labelKey] {
		case courseLabel:
			shelf.folders[archive.PathKey(".")] = entry.ID
		case folderLabel:
			shelf.folders[entry.AppProperties[pathKey]] = entry.ID
		case fileLabel:
			shelf.stored = append(shelf.stored, toStoredFile(entry))
		}
	}
	return shelf, nil
}

func (shelf *courseShelf) Files() []archive.StoredFile { return shelf.stored }

func (shelf *courseShelf) ReadCatalog(ctx context.Context) ([]byte, bool, error) {
	entries, err := shelf.files.search(ctx, map[string]string{courseKey: shelf.course.ID, labelKey: catalogLabel})
	if err != nil {
		return nil, false, err
	}
	shelf.catalogIDs = nil
	if shelf.writtenCatalogID != "" {
		shelf.catalogIDs = []string{shelf.writtenCatalogID}
	}
	for _, entry := range entries {
		if entry.ID != shelf.writtenCatalogID {
			shelf.catalogIDs = append(shelf.catalogIDs, entry.ID)
		}
	}
	if len(shelf.catalogIDs) == 0 {
		return nil, false, nil
	}
	if len(shelf.catalogIDs) > 1 {
		return nil, false, archive.ErrSeveralCatalogs
	}
	raw, err := shelf.files.read(ctx, shelf.catalogIDs[0])
	if errors.Is(err, errFileNotFound) {
		return nil, false, nil
	}
	return raw, err == nil, err
}

func (shelf *courseShelf) WriteCatalog(ctx context.Context, raw []byte) error {
	var replacedID string
	if len(shelf.catalogIDs) > 0 {
		replacedID = shelf.catalogIDs[0]
	}
	stored, err := shelf.send(ctx, replacedID, catalogFileName, shelf.labels(catalogLabel, ""), jsonContent(raw))
	if err != nil {
		return err
	}
	shelf.catalogIDs, shelf.writtenCatalogID = []string{stored.ID}, stored.ID
	return nil
}

func (shelf *courseShelf) Put(ctx context.Context, upload archive.Upload) (archive.StoredFile, error) {
	sent := content{mimeType: upload.ContentType, reader: upload.Content, sizeBytes: upload.SizeBytes, onSent: upload.OnSent}
	stored, err := shelf.send(ctx, upload.ReplacesID, upload.Path, shelf.labels(fileLabel, upload.Path), sent)
	if err != nil {
		return archive.StoredFile{}, err
	}
	return toStoredFile(stored), nil
}

func (shelf *courseShelf) Trash(ctx context.Context, fileID string) error {
	body, err := json.Marshal(map[string]bool{"trashed": true})
	if err != nil {
		return fmt.Errorf("encode the Drive change: %w", err)
	}
	err = shelf.files.retry(ctx, func() error {
		_, err := shelf.files.do(ctx, call{
			method:  http.MethodPatch,
			address: shelf.files.driveURL + "/files/" + url.PathEscape(fileID),
			header:  http.Header{"Content-Type": {metadataMimeType}},
			body:    body,
		})
		return err
	})
	if errors.Is(err, errFileNotFound) {
		return nil
	}
	return err
}

func (shelf *courseShelf) send(ctx context.Context, replacedID, filePath string, labels map[string]string, sent content) (file, error) {
	described := metadata{AppProperties: labels}
	if replacedID == "" {
		parentID, err := shelf.folder(ctx, path.Dir(filePath))
		if err != nil {
			return file{}, err
		}
		described.Name, described.Parents = path.Base(filePath), []string{parentID}
	}
	var session string
	err := shelf.files.retry(ctx, func() error {
		var err error
		session, err = shelf.files.startUpload(ctx, replacedID, described, sent.mimeType)
		return err
	})
	if err != nil {
		return file{}, err
	}
	return shelf.files.sendContent(ctx, session, sent)
}

func (shelf *courseShelf) folder(ctx context.Context, dir string) (string, error) {
	shelf.mutex.Lock()
	defer shelf.mutex.Unlock()
	return shelf.folderLocked(ctx, dir)
}

func (shelf *courseShelf) folderLocked(ctx context.Context, dir string) (string, error) {
	if known, found := shelf.folders[archive.PathKey(dir)]; found {
		return known, nil
	}
	described := metadata{Name: path.Base(dir), AppProperties: shelf.labels(folderLabel, dir)}
	findParent := func() (string, error) { return shelf.folderLocked(ctx, path.Dir(dir)) }
	if dir == "." {
		described = metadata{Name: shelf.course.Dir, AppProperties: shelf.labels(courseLabel, "")}
		findParent = func() (string, error) { return shelf.files.rootFolder(ctx) }
	}
	parentID, err := findParent()
	if err != nil {
		return "", err
	}
	described.Parents = []string{parentID}
	createdID, err := shelf.files.createFolder(ctx, described)
	if err != nil {
		return "", err
	}
	shelf.folders[archive.PathKey(dir)] = createdID
	return createdID, nil
}

func (shelf *courseShelf) labels(label, filePath string) map[string]string {
	labels := map[string]string{labelKey: label, courseKey: shelf.course.ID}
	if filePath != "" {
		labels[pathKey] = archive.PathKey(filePath)
	}
	return labels
}

func toStoredFile(entry file) archive.StoredFile {
	return archive.StoredFile{ID: entry.ID, PathKey: entry.AppProperties[pathKey], SizeBytes: entry.SizeBytes, MD5: entry.MD5Checksum}
}
