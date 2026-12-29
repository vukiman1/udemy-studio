package archive

import (
	"context"
	"io"
)

type Vault interface {
	Open(ctx context.Context, course CatalogCourse) (Shelf, error)
}

type Shelf interface {
	Files() []StoredFile
	ReadCatalog(ctx context.Context) (raw []byte, found bool, err error)
	WriteCatalog(ctx context.Context, raw []byte) error
	Put(ctx context.Context, upload Upload) (StoredFile, error)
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
