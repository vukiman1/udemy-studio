package archive

import (
	"context"
	"errors"
	"io"
)

var (
	ErrGoneFromDrive  = errors.New("a file is no longer on Drive")
	ErrFlaggedByDrive = errors.New("a file is marked as harmful by Google; download it by hand on Drive")
)

type Vault interface {
	Courses(ctx context.Context) ([]string, error)
	Open(ctx context.Context, course CatalogCourse) (Shelf, error)
}

type Shelf interface {
	Files() []StoredFile
	ReadCatalog(ctx context.Context) (raw []byte, found bool, err error)
	WriteCatalog(ctx context.Context, raw []byte) error
	Put(ctx context.Context, upload Upload) (StoredFile, error)
	Get(ctx context.Context, download Download) error
	Trash(ctx context.Context, fileID string) error
}

type Upload struct {
	ReplacesID  string
	Path        string
	ContentType string
	Content     io.ReaderAt
	SizeBytes   int64
	OnSent      func(delta int64)
}

type Download struct {
	FileID     string
	SizeBytes  int64
	Into       io.Writer
	OnReceived func(delta int64)
}
