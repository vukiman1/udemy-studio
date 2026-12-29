package googledrive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/vukiman1/udemy-studio/internal/archive"
)

var errDownloadAnswer = errors.New("the download answer from Google Drive makes no sense")

func (shelf *courseShelf) Get(ctx context.Context, download archive.Download) error {
	for start := int64(0); start < download.SizeBytes; {
		chunk, err := shelf.files.readChunk(ctx, download.FileID, start, min(chunkBytes, download.SizeBytes-start))
		if errors.Is(err, errFileNotFound) {
			return archive.ErrGoneFromDrive
		}
		if errors.Is(err, errFlaggedFile) {
			return archive.ErrFlaggedByDrive
		}
		if err != nil {
			return err
		}
		if _, err := download.Into.Write(chunk); err != nil {
			return fmt.Errorf("write the downloaded data: %w", err)
		}
		start += int64(len(chunk))
		download.OnReceived(int64(len(chunk)))
	}
	return nil
}

func (files *Files) readChunk(ctx context.Context, id string, start, sizeBytes int64) ([]byte, error) {
	var received answer
	err := files.retry(ctx, func() error {
		var err error
		received, err = files.do(ctx, call{
			method:  http.MethodGet,
			address: files.driveURL + "/files/" + url.PathEscape(id) + "?" + url.Values{"alt": {"media"}}.Encode(),
			header:  http.Header{"Range": {fmt.Sprintf("bytes=%d-%d", start, start+sizeBytes-1)}},
			timeout: chunkTimeout,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	isWholeFile := received.status == http.StatusOK && start == 0
	if (received.status != http.StatusPartialContent && !isWholeFile) || int64(len(received.body)) != sizeBytes {
		return nil, fmt.Errorf("%w: status %d with %d of %d bytes", errDownloadAnswer, received.status, len(received.body), sizeBytes)
	}
	return received.body, nil
}
