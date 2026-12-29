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
	"strings"
	"time"

	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	folderMimeType   = "application/vnd.google-apps.folder"
	jsonMimeType     = "application/json"
	metadataMimeType = "application/json; charset=UTF-8"
	fileFields       = "id,appProperties,md5Checksum,modifiedTime"
	listFields       = "nextPageToken,files(" + fileFields + ")"
	maxContentBytes  = 32 << 20
)

var (
	errFileNotFound         = errors.New("no such file on Google Drive")
	errForeignUploadAddress = errors.New("the upload address is not on the expected host")
)

type AccessTokens interface {
	WithAccessToken(ctx context.Context, call func(context.Context, secret.Secret) error) error
}

type file struct {
	ID            string            `json:"id"`
	AppProperties map[string]string `json:"appProperties"`
	MD5Checksum   string            `json:"md5Checksum"`
	ModifiedTime  time.Time         `json:"modifiedTime"`
}

type metadata struct {
	Name          string            `json:"name,omitempty"`
	MimeType      string            `json:"mimeType,omitempty"`
	Parents       []string          `json:"parents,omitempty"`
	AppProperties map[string]string `json:"appProperties"`
}

type call struct {
	method  string
	address string
	header  http.Header
	body    []byte
}

type answer struct {
	header http.Header
	body   []byte
}

type Files struct {
	driveURL  string
	uploadURL string
	access    AccessTokens
	http      *http.Client
}

func NewFiles(endpoints Endpoints, access AccessTokens) *Files {
	return &Files{driveURL: endpoints.Drive, uploadURL: endpoints.Upload, access: access, http: &http.Client{Timeout: requestTimeout}}
}

func (files *Files) search(ctx context.Context, properties map[string]string) ([]file, error) {
	terms := []string{"trashed = false"}
	for key, value := range properties {
		terms = append(terms, fmt.Sprintf("appProperties has { key='%s' and value='%s' }", key, value))
	}
	query := url.Values{"q": {strings.Join(terms, " and ")}, "fields": {listFields}, "orderBy": {"createdTime"}}
	var found []file
	for {
		var page struct {
			NextPageToken string `json:"nextPageToken"`
			Files         []file `json:"files"`
		}
		request := call{method: http.MethodGet, address: files.driveURL + "/files?" + query.Encode()}
		if err := files.doJSON(ctx, request, &page); err != nil {
			return nil, err
		}
		found = append(found, page.Files...)
		if page.NextPageToken == "" {
			return found, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
}

func (files *Files) createFolder(ctx context.Context, described metadata) (file, error) {
	described.MimeType = folderMimeType
	body, err := json.Marshal(described)
	if err != nil {
		return file{}, fmt.Errorf("encode the Drive folder: %w", err)
	}
	var created file
	err = files.doJSON(ctx, call{
		method:  http.MethodPost,
		address: files.driveURL + "/files?" + url.Values{"fields": {fileFields}}.Encode(),
		header:  http.Header{"Content-Type": {metadataMimeType}},
		body:    body,
	}, &created)
	return created, err
}

func (files *Files) create(ctx context.Context, described metadata, content []byte) (file, error) {
	return files.upload(ctx, http.MethodPost, files.uploadURL+"/files", described, content)
}

func (files *Files) update(ctx context.Context, id string, described metadata, content []byte) (file, error) {
	return files.upload(ctx, http.MethodPatch, files.uploadURL+"/files/"+url.PathEscape(id), described, content)
}

func (files *Files) upload(ctx context.Context, method, address string, described metadata, content []byte) (file, error) {
	body, err := json.Marshal(described)
	if err != nil {
		return file{}, fmt.Errorf("encode the Drive file: %w", err)
	}
	started, err := files.do(ctx, call{
		method:  method,
		address: address + "?" + url.Values{"uploadType": {"resumable"}, "fields": {fileFields}}.Encode(),
		header:  http.Header{"Content-Type": {metadataMimeType}, "X-Upload-Content-Type": {jsonMimeType}},
		body:    body,
	})
	if err != nil {
		return file{}, err
	}
	session := started.header.Get("Location")
	if !isSameHost(session, files.uploadURL) {
		return file{}, errForeignUploadAddress
	}
	var stored file
	err = files.doJSON(ctx, call{
		method:  http.MethodPut,
		address: session,
		header:  http.Header{"Content-Type": {jsonMimeType}},
		body:    content,
	}, &stored)
	return stored, err
}

func (files *Files) read(ctx context.Context, id string) ([]byte, error) {
	address := files.driveURL + "/files/" + url.PathEscape(id) + "?" + url.Values{"alt": {"media"}}.Encode()
	received, err := files.do(ctx, call{method: http.MethodGet, address: address})
	return received.body, err
}

func (files *Files) doJSON(ctx context.Context, request call, into any) error {
	received, err := files.do(ctx, request)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(received.body, into); err != nil {
		return fmt.Errorf("decode the Drive answer: %w", err)
	}
	return nil
}

func (files *Files) do(ctx context.Context, request call) (answer, error) {
	var received answer
	err := files.access.WithAccessToken(ctx, func(ctx context.Context, access secret.Secret) error {
		var err error
		received, err = files.send(ctx, request, access)
		return err
	})
	return received, err
}

func (files *Files) send(ctx context.Context, request call, access secret.Secret) (answer, error) {
	outgoing, err := http.NewRequestWithContext(ctx, request.method, request.address, bytes.NewReader(request.body))
	if err != nil {
		return answer{}, fmt.Errorf("build a Drive request: %w", err)
	}
	if request.header != nil {
		outgoing.Header = request.header.Clone()
	}
	outgoing.Header.Set("Authorization", "Bearer "+access.Reveal())
	response, err := files.http.Do(outgoing)
	if err != nil {
		return answer{}, unreachable(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxContentBytes))
	switch {
	case err != nil:
		return answer{}, unreachable(err)
	case response.StatusCode == http.StatusNotFound:
		return answer{}, errFileNotFound
	case response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices:
		return answer{}, nameDriveError(response.StatusCode, body)
	}
	return answer{header: response.Header, body: body}, nil
}

func isSameHost(address, expected string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return false
	}
	wanted, err := url.Parse(expected)
	return err == nil && parsed.Scheme == wanted.Scheme && parsed.Host == wanted.Host
}
