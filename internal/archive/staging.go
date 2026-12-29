package archive

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

const (
	stagingDir     = ".from-drive"
	restoredFile   = 0o644
	restoredFolder = 0o755
)

type Local interface {
	Lstat(name string) (fs.FileInfo, error)
	MkdirAll(name string, perm fs.FileMode) error
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	Rename(oldName, newName string) error
	Remove(name string) error
	RemoveAll(name string) error
}

type staging struct {
	files     fs.FS
	local     Local
	courseDir string
}

func (staged staging) path(filePath string) string {
	return path.Join(staged.courseDir, stagingDir, filePath)
}

func (staged staging) create(filePath string) (*os.File, error) {
	if err := staged.local.MkdirAll(path.Dir(staged.path(filePath)), restoredFolder); err != nil {
		return nil, fmt.Errorf("make a folder for %s: %w", filePath, err)
	}
	file, err := staged.local.OpenFile(staged.path(filePath), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, restoredFile)
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", filePath, err)
	}
	return file, nil
}

func (staged staging) holds(file CatalogFile) (bool, error) {
	info, err := staged.local.Lstat(staged.path(file.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for %s: %w", file.Path, err)
	}
	if info.Size() != file.SizeBytes {
		return false, nil
	}
	opened, err := staged.files.Open(staged.path(file.Path))
	if err != nil {
		return false, fmt.Errorf("open %s: %w", file.Path, err)
	}
	defer func() { _ = opened.Close() }()
	sum, err := md5Of(opened)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", file.Path, err)
	}
	return sum == file.MD5, nil
}

func (staged staging) prune(chapter string, wanted []CatalogFile) error {
	present, err := staged.list(chapter)
	if err != nil {
		return err
	}
	for _, file := range present {
		if slices.ContainsFunc(wanted, func(known CatalogFile) bool { return known.Path == file.Path }) {
			continue
		}
		if err := staged.local.RemoveAll(staged.path(file.Path)); err != nil {
			return fmt.Errorf("remove the leftover %s: %w", file.Path, err)
		}
	}
	return nil
}

func (staged staging) checkComplete(chapter string, wanted []CatalogFile) error {
	present, err := staged.list(chapter)
	if err != nil {
		return err
	}
	var presentBytes, wantedBytes int64
	for _, file := range present {
		presentBytes += file.SizeBytes
	}
	for _, file := range wanted {
		wantedBytes += file.SizeBytes
	}
	if len(present) != len(wanted) || presentBytes != wantedBytes {
		return fmt.Errorf("%w: %s has %d of %d files, some names may be the same on this disk", ErrDamagedDownload, chapter, len(present), len(wanted))
	}
	return nil
}

func (staged staging) install(chapter string) error {
	target := path.Join(staged.courseDir, chapter)
	isTaken, err := isTaken(staged.files, staged.local, target)
	if err != nil {
		return err
	}
	if isTaken {
		return fmt.Errorf("%w: %s", ErrChapterAppeared, chapter)
	}
	if err := staged.local.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("replace the empty folder of %s: %w", chapter, err)
	}
	if err := staged.local.Rename(staged.path(chapter), target); err != nil {
		return fmt.Errorf("move %s into the library: %w", chapter, err)
	}
	return nil
}

func (staged staging) installShared(filePath string) (isInstalled bool, err error) {
	target := path.Join(staged.courseDir, filePath)
	if _, err := staged.local.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := staged.local.Rename(staged.path(filePath), target); err != nil {
		return false, fmt.Errorf("move %s into the library: %w", filePath, err)
	}
	return true, nil
}

func (staged staging) checksums(files []CatalogFile) (map[string]Checksum, error) {
	found := make(map[string]Checksum, len(files))
	for _, file := range files {
		info, err := staged.local.Lstat(staged.path(file.Path))
		if err != nil {
			return nil, fmt.Errorf("look at %s: %w", file.Path, err)
		}
		found[file.Path] = Checksum{SizeBytes: info.Size(), ModifiedAt: info.ModTime(), MD5: file.MD5}
	}
	return found, nil
}

func (staged staging) sizes() (map[string]int64, error) {
	present, err := staged.list("")
	sizes := make(map[string]int64, len(present))
	for _, file := range present {
		sizes[file.Path] = file.SizeBytes
	}
	return sizes, err
}

func (staged staging) clear() error {
	if err := staged.local.RemoveAll(path.Join(staged.courseDir, stagingDir)); err != nil {
		return fmt.Errorf("remove the download folder: %w", err)
	}
	return nil
}

func (staged staging) list(chapter string) ([]coursefiles.File, error) {
	present, err := coursefiles.List(staged.files, staged.path(chapter))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for position := range present {
		present[position].Path = path.Join(chapter, present[position].Path)
	}
	return present, err
}

func isTaken(files fs.FS, local Local, target string) (bool, error) {
	info, err := local.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for %s: %w", target, err)
	}
	if !info.IsDir() {
		return true, nil
	}
	return hasEntries(files, target)
}

func hasEntries(files fs.FS, dir string) (bool, error) {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", dir, err)
	}
	return len(entries) > 0, nil
}

func chaptersHere(files fs.FS, courseDir string) (map[string]bool, error) {
	entries, err := fs.ReadDir(files, courseDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", courseDir, err)
	}
	here := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if here[entry.Name()], err = hasEntries(files, path.Join(courseDir, entry.Name())); err != nil {
			return nil, err
		}
	}
	return here, nil
}
