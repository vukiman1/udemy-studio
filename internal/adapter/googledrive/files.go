package googledrive

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	folderMimeType   = "application/vnd.google-apps.folder"
	jsonMimeType     = "application/json"
	metadataMimeType = "application/json; charset=UTF-8"
	fileFields       = "id,appProperties,md5Checksum,modifiedTime,size"
	listFields       = "nextPageToken,files(" + fileFields + ")"
	maxContentBytes  = 32 << 20
	searchPageSize   = "1000"

	rootFolderName = "Udemy Studio"
	labelKey       = "udemyStudio"
	rootLabel      = "root"
)

var (
	errFileNotFound         = errors.New("no such file on Google Drive")
	errFlaggedFile          = errors.New("the file is marked as harmful by Google Drive")
	errIDInUse              = errors.New("a file with this id is already on Google Drive")
	errNoFileID             = errors.New("no file id was given by Google Drive")
	errForeignUploadAddress = errors.New("the upload address is not on the expected host")
)

var queryEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

type AccessTokens interface {
	WithAccessToken(ctx context.Context, call func(context.Context, secret.Secret) error) error
}

type file struct {
	ID            string            `json:"id"`
	AppProperties map[string]string `json:"appProperties"`
	MD5Checksum   string            `json:"md5Checksum"`
	ModifiedTime  time.Time         `json:"modifiedTime"`
	SizeBytes     int64             `json:"size,string"`
}

type metadata struct {
	ID            string            `json:"id,omitempty"`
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
	timeout time.Duration
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

type Files struct {
	driveURL  string
	uploadURL string
	access    AccessTokens
	http      *http.Client
	wait      func(ctx context.Context, delay time.Duration) error

	creatingRoot sync.Mutex
}

func NewFiles(endpoints Endpoints, access AccessTokens) *Files {
	return &Files{driveURL: endpoints.Drive, uploadURL: endpoints.Upload, access: access, http: &http.Client{}, wait: waitWithJitter}
}

func (files *Files) search(ctx context.Context, properties map[string]string) ([]file, error) {
	terms := []string{"trashed = false"}
	for key, value := range properties {
		terms = append(terms, fmt.Sprintf("appProperties has { key='%s' and value='%s' }", key, queryEscaper.Replace(value)))
	}
	query := url.Values{"q": {strings.Join(terms, " and ")}, "fields": {listFields}, "orderBy": {"createdTime"}, "pageSize": {searchPageSize}}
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

func (files *Files) rootFolder(ctx context.Context) (string, error) {
	files.creatingRoot.Lock()
	defer files.creatingRoot.Unlock()
	found, err := files.search(ctx, map[string]string{labelKey: rootLabel})
	if err != nil {
		return "", err
	}
	if len(found) > 0 {
		return found[0].ID, nil
	}
	return files.createFolder(ctx, metadata{Name: rootFolderName, AppProperties: map[string]string{labelKey: rootLabel}})
}

func (files *Files) newID(ctx context.Context) (string, error) {
	var generated struct {
		IDs []string `json:"ids"`
	}
	address := files.driveURL + "/files/generateIds?" + url.Values{"count": {"1"}}.Encode()
	if err := files.doJSON(ctx, call{method: http.MethodGet, address: address}, &generated); err != nil {
		return "", err
	}
	if len(generated.IDs) == 0 {
		return "", errNoFileID
	}
	return generated.IDs[0], nil
}

func (files *Files) createFolder(ctx context.Context, described metadata) (string, error) {
	err := files.retry(ctx, func() error {
		var err error
		described.ID, err = files.newID(ctx)
		return err
	})
	if err != nil {
		return "", err
	}
	described.MimeType = folderMimeType
	body, err := json.Marshal(described)
	if err != nil {
		return "", fmt.Errorf("encode the Drive folder: %w", err)
	}
	err = files.retry(ctx, func() error {
		_, err := files.do(ctx, call{
			method:  http.MethodPost,
			address: files.driveURL + "/files",
			header:  http.Header{"Content-Type": {metadataMimeType}},
			body:    body,
		})
		return err
	})
	if err != nil && !errors.Is(err, errIDInUse) {
		return "", err
	}
	return described.ID, nil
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
	limited, cancel := context.WithTimeout(ctx, cmp.Or(request.timeout, requestTimeout))
	defer cancel()
	outgoing, err := http.NewRequestWithContext(limited, request.method, request.address, bytes.NewReader(request.body))
	if err != nil {
		return answer{}, fmt.Errorf("build a Drive request: %w", err)
	}
	if request.header != nil {
		outgoing.Header = request.header.Clone()
	}
	outgoing.Header.Set("Authorization", "Bearer "+access.Reveal())
	response, err := files.http.Do(outgoing)
	if ctx.Err() != nil {
		return answer{}, ctx.Err()
	}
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
	case response.StatusCode == http.StatusConflict:
		return answer{}, errIDInUse
	case response.StatusCode == http.StatusPermanentRedirect:
	case response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices:
		return answer{}, nameDriveError(response.StatusCode, body)
	}
	return answer{status: response.StatusCode, header: response.Header, body: body}, nil
}

func isSameHost(address, expected string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return false
	}
	wanted, err := url.Parse(expected)
	return err == nil && parsed.Scheme == wanted.Scheme && parsed.Host == wanted.Host
}
