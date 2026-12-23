package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite"
	"github.com/vukiman1/udemy-studio/internal/transcode"
)

const welcomeVideo = "course/01 - Intro/001 Welcome.mp4"

type workerApp struct {
	testApp
	leases *sqlite.CompressionLeaseStore
}

func newWorkerApp(t *testing.T) workerApp {
	t.Helper()
	database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	leases := sqlite.NewCompressionLeaseStore(database)
	app := newTestAppWithDeps(t, libraryFixture, func(deps *Deps) {
		deps.Compression = transcode.NewService(transcode.Deps{
			Catalog: deps.Catalog, Leases: leases, Tokens: sqlite.NewCompressionTokenStore(database),
			Logger: slog.New(slog.DiscardHandler),
		})
	})
	return workerApp{testApp: app, leases: leases}
}

// send makes a request and returns its status and body.
func (app workerApp) send(t *testing.T, method, path, token, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, app.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	read, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return response.StatusCode, read
}

func (app workerApp) makeToken(t *testing.T) string {
	t.Helper()
	status, body := app.send(t, http.MethodPost, "/api/compression/worker-token", "", "", nil)
	var created struct{ Token string }
	if err := json.Unmarshal(body, &created); err != nil || status != http.StatusCreated || created.Token == "" {
		t.Fatalf("make token = %d, %s, %v", status, body, err)
	}
	return created.Token
}

const claimBody = `{"worker": {"name": "mac-mini", "os": "darwin", "cores": 10}}`

func TestMachinesAreKeptOutUntilATokenIsMadeAndThenNeedIt(t *testing.T) {
	app := newWorkerApp(t)
	if status, _ := app.send(t, http.MethodPost, "/api/compression/claims", "anything", claimBody, nil); status != http.StatusNotFound {
		t.Fatalf("claim before any token = %d, want 404", status)
	}
	first := app.makeToken(t)
	token := app.makeToken(t)

	cases := []struct {
		name    string
		token   string
		headers map[string]string
		body    string
		want    int
	}{
		{name: "no token", body: claimBody, want: http.StatusUnauthorized},
		{name: "replaced token", token: first, body: claimBody, want: http.StatusUnauthorized},
		{name: "through Cloudflare", token: token, headers: map[string]string{"Cf-Ray": "8f0c-SIN"}, body: claimBody, want: http.StatusNotFound},
		{name: "reserved name", token: token, body: `{"worker": {"name": "server"}}`, want: http.StatusBadRequest},
		{name: "nothing queued", token: token, body: claimBody, want: http.StatusNoContent},
	}
	for _, test := range cases {
		if status, _ := app.send(t, http.MethodPost, "/api/compression/claims", test.token, test.body, test.headers); status != test.want {
			t.Errorf("%s: claim = %d, want %d", test.name, status, test.want)
		}
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/claims/gone/heartbeat", token, `{"videos": []}`, nil); status != http.StatusConflict {
		t.Errorf("heartbeat of a claim holding nothing = %d, want 409", status)
	}
}

func TestTheSourceGoesOnlyToTheClaimHoldingItAndResumes(t *testing.T) {
	app := newWorkerApp(t)
	token := app.makeToken(t)
	now := time.Now()
	lease := transcode.Lease{Path: welcomeVideo, ClaimID: "claim-1", Worker: "mac-mini", ExpiresAt: now.Add(time.Minute)}
	if _, acquired, err := app.leases.Acquire(t.Context(), lease, now); err != nil || !acquired {
		t.Fatalf("Acquire = %v, %v", acquired, err)
	}
	video := app.lectureID(t, 1)

	status, body := app.send(t, http.MethodGet, "/api/compression/claims/claim-1/videos/"+video+"/source", token, "", map[string]string{"Range": "bytes=4-7"})
	if status != http.StatusPartialContent || string(body) != videoBytes[4:8] {
		t.Errorf("ranged source = %d %q, want 206 %q", status, body, videoBytes[4:8])
	}
	if status, _ := app.send(t, http.MethodGet, "/api/compression/claims/claim-2/videos/"+video+"/source", token, "", nil); status != http.StatusConflict {
		t.Errorf("source for a claim not holding it = %d, want 409", status)
	}
	if status, _ := app.send(t, http.MethodGet, "/api/compression/claims/claim-1/videos/"+video+"/source", "", "", nil); status != http.StatusUnauthorized {
		t.Errorf("source without the token = %d, want 401", status)
	}
}
