package googledrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	chunkBytes   = 8 << 20
	chunkTimeout = 5 * time.Minute
)

var (
	errUploadStuck  = errors.New("no more data is being accepted by Google Drive")
	errUploadAnswer = errors.New("the upload answer from Google Drive makes no sense")
)

type content struct {
	mimeType  string
	reader    io.ReaderAt
	sizeBytes int64
	onSent    func(delta int64)
}

func jsonContent(raw []byte) content {
	return content{mimeType: jsonMimeType, reader: bytes.NewReader(raw), sizeBytes: int64(len(raw)), onSent: func(int64) {}}
}

func (files *Files) create(ctx context.Context, described metadata, sent content) (file, error) {
	session, err := files.startUpload(ctx, "", described, sent.mimeType)
	if err != nil {
		return file{}, err
	}
	return files.sendContent(ctx, session, sent)
}

func (files *Files) update(ctx context.Context, id string, described metadata, sent content) (file, error) {
	session, err := files.startUpload(ctx, id, described, sent.mimeType)
	if err != nil {
		return file{}, err
	}
	return files.sendContent(ctx, session, sent)
}

func (files *Files) startUpload(ctx context.Context, replacedID string, described metadata, mimeType string) (string, error) {
	body, err := json.Marshal(described)
	if err != nil {
		return "", fmt.Errorf("encode the Drive file: %w", err)
	}
	method, address := http.MethodPost, files.uploadURL+"/files"
	if replacedID != "" {
		method, address = http.MethodPatch, address+"/"+url.PathEscape(replacedID)
	}
	started, err := files.do(ctx, call{
		method:  method,
		address: address + "?" + url.Values{"uploadType": {"resumable"}, "fields": {fileFields}}.Encode(),
		header:  http.Header{"Content-Type": {metadataMimeType}, "X-Upload-Content-Type": {mimeType}},
		body:    body,
	})
	if err != nil {
		return "", err
	}
	session := started.header.Get("Location")
	if !isSameHost(session, files.uploadURL) {
		return "", errForeignUploadAddress
	}
	return session, nil
}

func (files *Files) sendContent(ctx context.Context, session string, sent content) (file, error) {
	var confirmed int64
	failures := 0
	isAsking := false
	for {
		request, err := sent.request(session, confirmed, isAsking)
		if err != nil {
			return file{}, err
		}
		received, err := files.do(ctx, request)
		if err != nil && !isWorthRetrying(err) {
			return file{}, err
		}
		if err == nil && received.status != http.StatusPermanentRedirect {
			sent.onSent(sent.sizeBytes - confirmed)
			return decodeFile(received.body)
		}
		hasAdvanced := false
		if err == nil {
			reached, rangeErr := receivedBytes(received.header.Get("Range"), sent.sizeBytes)
			if rangeErr != nil {
				return file{}, rangeErr
			}
			sent.onSent(reached - confirmed)
			hasAdvanced = reached > confirmed
			confirmed = reached
		}
		switch {
		case hasAdvanced:
			failures = 0
		case err == nil && isAsking:
		case failures == len(retryDelays):
			if err != nil {
				return file{}, err
			}
			return file{}, errUploadStuck
		default:
			if err := files.wait(ctx, retryDelays[failures]); err != nil {
				return file{}, err
			}
			failures++
		}
		isAsking = err != nil
	}
}

func (sent content) request(session string, start int64, isAsking bool) (call, error) {
	total := strconv.FormatInt(sent.sizeBytes, 10)
	request := call{method: http.MethodPut, address: session, timeout: chunkTimeout, header: http.Header{"Content-Type": {sent.mimeType}}}
	if isAsking || sent.sizeBytes == 0 {
		request.header.Set("Content-Range", "bytes */"+total)
		return request, nil
	}
	request.body = make([]byte, min(chunkBytes, sent.sizeBytes-start))
	if _, err := sent.reader.ReadAt(request.body, start); err != nil && !errors.Is(err, io.EOF) {
		return call{}, fmt.Errorf("read the file to send: %w", err)
	}
	request.header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%s", start, start+int64(len(request.body))-1, total))
	return request, nil
}

func receivedBytes(header string, sizeBytes int64) (int64, error) {
	if header == "" {
		return 0, nil
	}
	_, last, _ := strings.Cut(header, "-")
	position, err := strconv.ParseInt(last, 10, 64)
	if err != nil || position < 0 || position >= sizeBytes {
		return 0, fmt.Errorf("%w: range %q of %d bytes", errUploadAnswer, header, sizeBytes)
	}
	return position + 1, nil
}

func decodeFile(raw []byte) (file, error) {
	var stored file
	if err := json.Unmarshal(raw, &stored); err != nil {
		return file{}, fmt.Errorf("decode the Drive answer: %w", err)
	}
	return stored, nil
}
