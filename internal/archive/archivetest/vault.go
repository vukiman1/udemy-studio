package archivetest

import (
	"context"
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/vukiman1/udemy-studio/internal/archive"
)

type Item struct {
	ID        string
	CourseID  string
	Path      string
	Content   string
	IsTrashed bool
}

type Vault struct {
	mutex     sync.Mutex
	items     []Item
	catalogs  map[string]string
	err       error
	beforePut func(ctx context.Context, path string) error
	afterPut  func(path string)
	beforeGet func(ctx context.Context, path string) error
	alterGet  func(path, content string) string
	onOpen    func()
}

func NewVault() *Vault { return &Vault{catalogs: map[string]string{}} }

func (vault *Vault) Fail(err error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.err = err
}

func (vault *Vault) BeforePut(hook func(ctx context.Context, path string) error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.beforePut = hook
}

func (vault *Vault) AfterPut(hook func(path string)) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.afterPut = hook
}

func (vault *Vault) BeforeGet(hook func(ctx context.Context, path string) error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.beforeGet = hook
}

func (vault *Vault) AlterGet(hook func(path, content string) string) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.alterGet = hook
}

func (vault *Vault) OnOpen(hook func()) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.onOpen = hook
}

func (vault *Vault) Lose(path string) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	for index := range vault.items {
		vault.items[index].IsTrashed = vault.items[index].IsTrashed || vault.items[index].Path == path
	}
}

func (vault *Vault) SetCatalog(courseID, raw string) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.catalogs[courseID] = raw
}

func (vault *Vault) Catalog(courseID string) string {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	return vault.catalogs[courseID]
}

func (vault *Vault) Add(courseID, path, content string) archive.CatalogFile {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	stored := vault.keep("", courseID, path, content)
	return archive.CatalogFile{Path: path, SizeBytes: stored.SizeBytes, MD5: stored.MD5}
}

func (vault *Vault) Paths() []string {
	return vault.paths(func(item Item) bool { return !item.IsTrashed })
}

func (vault *Vault) Trashed() []string {
	return vault.paths(func(item Item) bool { return item.IsTrashed })
}

func (vault *Vault) Content(path string) string {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	index := slices.IndexFunc(vault.items, func(item Item) bool { return item.Path == path && !item.IsTrashed })
	if index < 0 {
		return ""
	}
	return vault.items[index].Content
}

func (vault *Vault) Courses(context.Context) ([]string, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	var courseIDs []string
	for courseID, raw := range vault.catalogs {
		if raw != "" {
			courseIDs = append(courseIDs, courseID)
		}
	}
	return courseIDs, vault.err
}

func (vault *Vault) Open(_ context.Context, course archive.CatalogCourse) (archive.Shelf, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	if vault.err != nil {
		return nil, vault.err
	}
	if vault.onOpen != nil {
		vault.onOpen()
	}
	opened := &shelf{vault: vault, courseID: course.ID}
	for _, item := range vault.items {
		if item.CourseID == course.ID && !item.IsTrashed {
			opened.files = append(opened.files, toStored(item))
		}
	}
	return opened, nil
}

func (vault *Vault) paths(isWanted func(item Item) bool) []string {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	var paths []string
	for _, item := range vault.items {
		if isWanted(item) {
			paths = append(paths, item.Path)
		}
	}
	slices.Sort(paths)
	return paths
}

func (vault *Vault) keep(replacedID, courseID, path, content string) archive.StoredFile {
	if index := slices.IndexFunc(vault.items, func(item Item) bool { return item.ID == replacedID }); index >= 0 {
		vault.items[index].Content = content
		return toStored(vault.items[index])
	}
	item := Item{ID: fmt.Sprintf("file-%d", len(vault.items)+1), CourseID: courseID, Path: path, Content: content}
	vault.items = append(vault.items, item)
	return toStored(item)
}

type shelf struct {
	vault    *Vault
	courseID string
	files    []archive.StoredFile
}

func (opened *shelf) Files() []archive.StoredFile { return opened.files }

func (opened *shelf) ReadCatalog(context.Context) ([]byte, bool, error) {
	raw := opened.vault.Catalog(opened.courseID)
	return []byte(raw), raw != "", nil
}

func (opened *shelf) WriteCatalog(ctx context.Context, raw []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	opened.vault.SetCatalog(opened.courseID, string(raw))
	return nil
}

func (opened *shelf) Put(ctx context.Context, upload archive.Upload) (archive.StoredFile, error) {
	opened.vault.mutex.Lock()
	hook, afterPut := opened.vault.beforePut, opened.vault.afterPut
	opened.vault.mutex.Unlock()
	if hook != nil {
		if err := hook(ctx, upload.Path); err != nil {
			return archive.StoredFile{}, err
		}
	}
	content, err := io.ReadAll(io.NewSectionReader(upload.Content, 0, upload.SizeBytes))
	if err != nil {
		return archive.StoredFile{}, fmt.Errorf("read %s: %w", upload.Path, err)
	}
	if afterPut != nil {
		afterPut(upload.Path)
	}
	upload.OnSent(upload.SizeBytes)
	opened.vault.mutex.Lock()
	defer opened.vault.mutex.Unlock()
	return opened.vault.keep(upload.ReplacesID, opened.courseID, upload.Path, string(content)), nil
}

func (opened *shelf) Get(ctx context.Context, download archive.Download) error {
	opened.vault.mutex.Lock()
	hook, alter := opened.vault.beforeGet, opened.vault.alterGet
	index := slices.IndexFunc(opened.vault.items, func(item Item) bool { return item.ID == download.FileID && !item.IsTrashed })
	var wanted Item
	if index >= 0 {
		wanted = opened.vault.items[index]
	}
	opened.vault.mutex.Unlock()
	if index < 0 {
		return archive.ErrGoneFromDrive
	}
	if hook != nil {
		if err := hook(ctx, wanted.Path); err != nil {
			return err
		}
	}
	if alter != nil {
		wanted.Content = alter(wanted.Path, wanted.Content)
	}
	if _, err := io.WriteString(download.Into, wanted.Content); err != nil {
		return err
	}
	download.OnReceived(int64(len(wanted.Content)))
	return nil
}

func (opened *shelf) Trash(_ context.Context, fileID string) error {
	opened.vault.mutex.Lock()
	defer opened.vault.mutex.Unlock()
	for index := range opened.vault.items {
		if opened.vault.items[index].ID == fileID {
			opened.vault.items[index].IsTrashed = true
		}
	}
	return nil
}

func toStored(item Item) archive.StoredFile {
	sum := md5.Sum([]byte(item.Content)) //nolint:gosec // reason: Drive reports MD5, it is not used for security
	return archive.StoredFile{ID: item.ID, PathKey: archive.PathKey(item.Path), SizeBytes: int64(len(item.Content)), MD5: hex.EncodeToString(sum[:])}
}
