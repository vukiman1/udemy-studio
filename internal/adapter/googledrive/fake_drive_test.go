package googledrive

import (
	"bytes"
	"crypto/md5" //nolint:gosec // reason: Drive reports MD5, it is not used for security
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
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
	Size          int64             `json:"size,string,omitempty"`
	Trashed       bool              `json:"trashed"`
	ModifiedTime  time.Time         `json:"modifiedTime"`
	content       []byte
}

type fakeSession struct {
	file     fakeFile
	received []byte
	isStored bool
}

type fakeDrive struct {
	mutex         sync.Mutex
	uploadAddress string
	files         []fakeFile
	sessions      map[string]*fakeSession
	lastID        int
	refusal       *reply
	contentPuts   int
	receivedBytes int
	interrupt     func(put int, content []byte) (kept int, instead *reply)
	readRanges    []string
	lastQuery     string
	interruptRead func(read int) *reply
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
		drive.receive(writer, request, id, body)
	case isUpload:
		drive.startUpload(writer, request, id, body)
	case id == "generateIds":
		_ = json.NewEncoder(writer).Encode(map[string]any{"ids": []string{drive.newID()}})
	case request.Method == http.MethodPatch:
		index := drive.index(id)
		_ = json.Unmarshal(body, &drive.files[index])
		_ = json.NewEncoder(writer).Encode(drive.files[index])
	case request.Method == http.MethodPost:
		var created fakeFile
		_ = json.Unmarshal(body, &created)
		if drive.index(created.ID) >= 0 {
			http.Error(writer, `{"error":{"errors":[{"reason":"fileIdInUse"}]}}`, http.StatusConflict)
			return
		}
		drive.files = append(drive.files, created)
		_ = json.NewEncoder(writer).Encode(created)
	case request.URL.Query().Get("alt") == "media":
		index := drive.index(id)
		if index < 0 {
			http.Error(writer, `{"error":{"errors":[{"reason":"notFound"}]}}`, http.StatusNotFound)
			return
		}
		drive.serve(writer, request, drive.files[index].content)
	default:
		drive.search(writer, request)
	}
}

func (drive *fakeDrive) serve(writer http.ResponseWriter, request *http.Request, content []byte) {
	drive.readRanges = append(drive.readRanges, request.Header.Get("Range"))
	var instead *reply
	if drive.interruptRead != nil {
		instead = drive.interruptRead(len(drive.readRanges))
	}
	switch {
	case instead == nil:
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(content))
	case instead.isCut:
		writer.Header().Set("Content-Length", strconv.Itoa(len(content)))
		_, _ = writer.Write(content[:len(content)/3])
		panic(http.ErrAbortHandler)
	default:
		writer.WriteHeader(instead.status)
		_, _ = io.WriteString(writer, instead.body)
	}
}

func (drive *fakeDrive) startUpload(writer http.ResponseWriter, request *http.Request, id string, metadata []byte) {
	file := fakeFile{}
	if request.Method == http.MethodPatch {
		index := drive.index(id)
		if index < 0 {
			http.Error(writer, `{}`, http.StatusNotFound)
			return
		}
		file = drive.files[index]
	} else {
		file.ID = drive.newID()
	}
	_ = json.Unmarshal(metadata, &file)
	if drive.sessions == nil {
		drive.sessions = map[string]*fakeSession{}
	}
	session := fmt.Sprintf("session-%d", len(drive.sessions)+1)
	drive.sessions[session] = &fakeSession{file: file}
	writer.Header().Set("Location", drive.uploadAddress+"/upload/files/"+session)
}

func (drive *fakeDrive) receive(writer http.ResponseWriter, request *http.Request, id string, content []byte) {
	session := drive.sessions[id]
	sentRange, total, _ := strings.Cut(strings.TrimPrefix(request.Header.Get("Content-Range"), "bytes "), "/")
	totalBytes, _ := strconv.Atoi(total)
	var instead *reply
	if sentRange != "*" {
		start, _, _ := strings.Cut(sentRange, "-")
		if start != strconv.Itoa(len(session.received)) {
			http.Error(writer, "the chunk does not follow the received bytes", http.StatusBadRequest)
			return
		}
		drive.contentPuts++
		kept := len(content)
		if drive.interrupt != nil {
			kept, instead = drive.interrupt(drive.contentPuts, content)
		}
		drive.receivedBytes += kept
		session.received = append(session.received, content[:kept]...)
	}
	if len(session.received) == totalBytes && !session.isStored {
		session.file = drive.store(session.file, session.received)
		session.isStored = true
	}
	switch {
	case instead != nil && instead.isCut:
		panic(http.ErrAbortHandler)
	case instead != nil:
		writer.WriteHeader(instead.status)
		_, _ = io.WriteString(writer, instead.body)
	case session.isStored:
		_ = json.NewEncoder(writer).Encode(session.file)
	default:
		if len(session.received) > 0 {
			writer.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(session.received)-1))
		}
		writer.WriteHeader(http.StatusPermanentRedirect)
	}
}

func (drive *fakeDrive) store(file fakeFile, content []byte) fakeFile {
	sum := md5.Sum(content) //nolint:gosec // reason: Drive reports MD5, it is not used for security
	file.content, file.MD5Checksum, file.Size = content, hex.EncodeToString(sum[:]), int64(len(content))
	file.ModifiedTime = time.Date(2026, 12, 29, 7, 20, 0, 0, time.UTC)
	if index := drive.index(file.ID); index >= 0 {
		drive.files[index] = file
	} else {
		drive.files = append(drive.files, file)
	}
	return file
}

func (drive *fakeDrive) newID() string {
	drive.lastID++
	return fmt.Sprintf("id-%d", drive.lastID)
}

func (drive *fakeDrive) search(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	drive.lastQuery = query.Get("q")
	if !strings.Contains(query.Get("q"), "trashed = false") {
		http.Error(writer, "trashed files were not left out", http.StatusTeapot)
		return
	}
	var found []fakeFile
	for _, file := range drive.files {
		if !file.Trashed && matches(file, query.Get("q")) {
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
