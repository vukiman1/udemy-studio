package googledrive

import (
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const fakePageSize = 2

var propertyTerm = regexp.MustCompile(`key='(\w+)' and value='(\w+)'`)

type fakeFile struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	MimeType      string            `json:"mimeType"`
	Parents       []string          `json:"parents"`
	AppProperties map[string]string `json:"appProperties"`
	MD5Checksum   string            `json:"md5Checksum,omitempty"`
	ModifiedTime  time.Time         `json:"modifiedTime"`
	content       []byte
}

type fakeDrive struct {
	mutex         sync.Mutex
	uploadAddress string
	files         []fakeFile
	pending       map[string]fakeFile
	refusal       *reply
}

func (drive *fakeDrive) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	drive.mutex.Lock()
	defer drive.mutex.Unlock()
	body, _ := io.ReadAll(request.Body)
	id := request.URL.Path[strings.LastIndex(request.URL.Path, "/")+1:]
	isUpload := strings.HasPrefix(request.URL.Path, "/upload/")
	switch {
	case drive.refusal != nil:
		writer.WriteHeader(drive.refusal.status)
		_, _ = io.WriteString(writer, drive.refusal.body)
	case request.Header.Get("Authorization") != "Bearer "+testAccessToken:
		http.Error(writer, "{}", http.StatusUnauthorized)
	case isUpload && request.Method == http.MethodPut:
		drive.finishUpload(writer, id, body)
	case isUpload:
		drive.startUpload(writer, request, id, body)
	case request.Method == http.MethodPost:
		created := fakeFile{ID: fmt.Sprintf("id-%d", len(drive.files)+1)}
		_ = json.Unmarshal(body, &created)
		drive.files = append(drive.files, created)
		_ = json.NewEncoder(writer).Encode(created)
	case request.URL.Query().Get("alt") == "media":
		index := drive.index(id)
		if index < 0 {
			http.Error(writer, `{"error":{"errors":[{"reason":"notFound"}]}}`, http.StatusNotFound)
			return
		}
		_, _ = writer.Write(drive.files[index].content)
	default:
		drive.search(writer, request)
	}
}

func (drive *fakeDrive) startUpload(writer http.ResponseWriter, request *http.Request, id string, metadata []byte) {
	file := fakeFile{ID: fmt.Sprintf("id-%d", len(drive.files)+1)}
	if request.Method == http.MethodPatch {
		index := drive.index(id)
		if index < 0 {
			http.Error(writer, `{}`, http.StatusNotFound)
			return
		}
		file = drive.files[index]
	}
	_ = json.Unmarshal(metadata, &file)
	drive.pending = map[string]fakeFile{"session": file}
	writer.Header().Set("Location", drive.uploadAddress+"/upload/files/session")
}

func (drive *fakeDrive) finishUpload(writer http.ResponseWriter, session string, content []byte) {
	file := drive.pending[session]
	sum := md5.Sum(content) //nolint:gosec // reason: Drive reports MD5, it is not used for security
	file.content, file.MD5Checksum = content, hex.EncodeToString(sum[:])
	file.ModifiedTime = time.Date(2026, 12, 29, 7, 20, 0, 0, time.UTC)
	if index := drive.index(file.ID); index >= 0 {
		drive.files[index] = file
	} else {
		drive.files = append(drive.files, file)
	}
	_ = json.NewEncoder(writer).Encode(file)
}

func (drive *fakeDrive) search(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	if !strings.Contains(query.Get("q"), "trashed = false") {
		http.Error(writer, "trashed files were not left out", http.StatusTeapot)
		return
	}
	var found []fakeFile
	for _, file := range drive.files {
		if matches(file, query.Get("q")) {
			found = append(found, file)
		}
	}
	start := 0
	_, _ = fmt.Sscanf(query.Get("pageToken"), "from-%d", &start)
	end := min(start+fakePageSize, len(found))
	answer := map[string]any{"files": found[start:end]}
	if end < len(found) {
		answer["nextPageToken"] = fmt.Sprintf("from-%d", end)
	}
	_ = json.NewEncoder(writer).Encode(answer)
}

func matches(file fakeFile, query string) bool {
	for _, term := range propertyTerm.FindAllStringSubmatch(query, -1) {
		if file.AppProperties[term[1]] != term[2] {
			return false
		}
	}
	return true
}

func (drive *fakeDrive) index(id string) int {
	return slices.IndexFunc(drive.files, func(file fakeFile) bool { return file.ID == id })
}
