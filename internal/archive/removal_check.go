package archive

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/vukiman1/udemy-studio/internal/coursefiles"
)

const (
	finderSettingsFile   = ".DS_Store"
	finderMetadataPrefix = "._"
)

var ErrNotSafeToRemove = errors.New("the chapter cannot be removed from this machine")

func checkRemovable(chapter string, local []coursefiles.File, checksums map[string]Checksum, catalog Catalog, stored []StoredFile) error {
	recorded := chapterFiles(catalog, chapter)
	if len(recorded) == 0 {
		return fmt.Errorf("%w: %s is not on Drive", ErrNotSafeToRemove, chapter)
	}
	onDrive := catalog.locate(stored)
	for _, file := range recorded {
		if !file.isIntactIn(onDrive) {
			return fmt.Errorf("%w: %s is not on Drive as it was sent", ErrNotSafeToRemove, file.Path)
		}
	}
	for _, file := range local {
		if !slices.ContainsFunc(recorded, func(sent CatalogFile) bool { return sent.Path == file.Path }) {
			return fmt.Errorf("%w: %s is not on Drive", ErrNotSafeToRemove, file.Path)
		}
		if !isStored(file, checksums[file.Path], onDrive) {
			return fmt.Errorf("%w: %s changed since it was sent", ErrNotSafeToRemove, file.Path)
		}
	}
	return nil
}

func listEverything(files fs.FS, parentDir, chapter string) ([]coursefiles.File, error) {
	var listed []coursefiles.File
	err := fs.WalkDir(files, path.Join(parentDir, chapter), func(walked string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		filePath := strings.TrimPrefix(walked, parentDir+"/")
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%w: %s is not a plain file", ErrNotSafeToRemove, filePath)
		}
		if entry.Name() == finderSettingsFile || strings.HasPrefix(entry.Name(), finderMetadataPrefix) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		listed = append(listed, coursefiles.File{Path: filePath, SizeBytes: info.Size(), ModifiedAt: info.ModTime()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", chapter, err)
	}
	return listed, nil
}
