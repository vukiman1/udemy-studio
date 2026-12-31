package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode"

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
			Catalog: deps.Catalog, Leases: leases, History: sqlite.NewCompressionHistoryStore(database), Machines: sqlite.NewCompressionMachineStore(database), Staged: sqlite.NewCompressionStagedStore(database), Events: sqlite.NewCompressionEventStore(database),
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

type listedMachine struct {
	ID         string
	Name       string
	IsOnline   bool
	LastSeenAt *time.Time
}

type listedMachines struct {
	Machines []listedMachine
	Requests []struct {
		ID   string
		Host struct {
			Name  string
			CPU   string
			Cores int
		}
		Use struct{ CPUPercent float64 }
	}
	AcceptsRequests bool
}

func (app workerApp) machines(t *testing.T) listedMachines {
	t.Helper()
	status, body := app.send(t, http.MethodGet, "/api/compression/machines", "", "", nil)
	var listed listedMachines
	if err := json.Unmarshal(body, &listed); err != nil || status != http.StatusOK {
		t.Fatalf("machines = %d %s, %v", status, body, err)
	}
	return listed
}

const hostBody = `{"name": "Ans-Laptop", "os": "macOS 27.3", "cpu": "Apple M1 Pro", "cores": 10, "memoryBytes": 17179869184, "cpuPercent": 35.5}`

func (app workerApp) requestSession(t *testing.T) string {
	t.Helper()
	status, body := app.send(t, http.MethodPost, sessionPath, "", hostBody, nil)
	var created struct{ Token string }
	if err := json.Unmarshal(body, &created); err != nil || status != http.StatusCreated || created.Token == "" {
		t.Fatalf("token = %d, %s, %v", status, body, err)
	}
	return created.Token
}

func (app workerApp) answerRequest(t *testing.T, answer string) {
	t.Helper()
	requests := app.machines(t).Requests
	if len(requests) != 1 {
		t.Fatalf("requests = %+v; want one", requests)
	}
	if status, body := app.send(t, http.MethodPost, "/api/compression/requests/"+requests[0].ID, "", answer, nil); status != http.StatusNoContent {
		t.Fatalf("answer = %d %s", status, body)
	}
}

const rejection = `{"isApproved": false}`

func approval(name string) string { return `{"isApproved": true, "name": "` + name + `"}` }

func (app workerApp) connect(t *testing.T, name string) string {
	t.Helper()
	token := app.requestSession(t)
	app.answerRequest(t, approval(name))
	return token
}

func TestOnlyAnApprovedSessionReachesTheWorkerRoutes(t *testing.T) {
	app := newWorkerApp(t)
	approved, other := app.connect(t, "MacBook"), app.connect(t, "mac-mini")
	rejected := app.requestSession(t)
	app.answerRequest(t, rejection)
	waiting := app.requestSession(t)

	cases := []struct {
		name    string
		token   string
		headers map[string]string
		want    int
	}{
		{name: "no token", want: http.StatusUnauthorized},
		{name: "without Bearer", headers: map[string]string{"Authorization": other}, want: http.StatusUnauthorized},
		{name: "waiting for approval", token: waiting, want: http.StatusUnauthorized},
		{name: "rejected", token: rejected, want: http.StatusUnauthorized},
		{name: "through Cloudflare without the token", headers: map[string]string{"Cf-Ray": "8f0c-SIN"}, want: http.StatusUnauthorized},
		{name: "through Cloudflare", token: approved, headers: map[string]string{"Cf-Ray": "8f0c-SIN"}, want: http.StatusNoContent},
		{name: "a second machine", token: other, want: http.StatusNoContent},
	}
	for _, test := range cases {
		if status, _ := app.send(t, http.MethodPost, "/api/compression/claims", test.token, `{}`, test.headers); status != test.want {
			t.Errorf("%s: claim = %d, want %d", test.name, status, test.want)
		}
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/claims/gone/heartbeat", approved, `{"videos": []}`, nil); status != http.StatusConflict {
		t.Errorf("heartbeat of a claim holding nothing = %d, want 409", status)
	}

	if status, _ := app.send(t, http.MethodDelete, sessionPath, other, "", nil); status != http.StatusNoContent {
		t.Fatalf("quit = %d, want 204", status)
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/claims", other, `{}`, nil); status != http.StatusUnauthorized {
		t.Errorf("claim after quitting = %d, want 401", status)
	}
	for _, machine := range app.machines(t).Machines {
		if machine.Name != "MacBook" {
			continue
		}
		for _, want := range []int{http.StatusNoContent, http.StatusNotFound} {
			if status, _ := app.send(t, http.MethodDelete, "/api/compression/machines/"+machine.ID, "", "", nil); status != want {
				t.Fatalf("remove = %d, want %d", status, want)
			}
		}
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/claims", approved, `{}`, nil); status != http.StatusUnauthorized {
		t.Errorf("claim of a removed machine = %d, want 401", status)
	}
	if machines := app.machines(t).Machines; len(machines) != 1 || machines[0].Name != "mac-mini" || machines[0].IsOnline || machines[0].LastSeenAt == nil {
		t.Errorf("machines = %+v; want only mac-mini, offline", machines)
	}
}

func TestAWaitingMachineAsksWhetherItWasLetIn(t *testing.T) {
	app := newWorkerApp(t)
	for answer, want := range map[string]string{approval("MacBook"): `"approved"`, rejection: `"rejected"`} {
		token := app.requestSession(t)
		if status, body := app.send(t, http.MethodGet, sessionPath, token, "", nil); status != http.StatusOK || !strings.Contains(string(body), `"waiting"`) {
			t.Errorf("before the answer = %d %s, want waiting", status, body)
		}
		if request := app.machines(t).Requests[0]; request.Host.Name != "Ans-Laptop" || request.Host.CPU != "Apple M1 Pro" || request.Host.Cores != 10 || request.Use.CPUPercent != 35.5 {
			t.Errorf("request = %+v; want the computer that asks", request)
		}
		app.answerRequest(t, answer)
		if status, body := app.send(t, http.MethodGet, sessionPath, token, "", nil); status != http.StatusOK || !strings.Contains(string(body), want) {
			t.Errorf("after the answer = %d %s, want %s", status, body, want)
		}
	}
	if status, _ := app.send(t, http.MethodGet, sessionPath, "made up", "", nil); status != http.StatusUnauthorized {
		t.Errorf("a made up token = %d, want 401", status)
	}
	oversized := `{"name": "` + strings.Repeat("x", maxSessionBodyBytes) + `", "os": "macOS", "cores": 10}`
	if status, _ := app.send(t, http.MethodPost, sessionPath, "", oversized, nil); status != http.StatusBadRequest {
		t.Errorf("an oversized request = %d, want 400", status)
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/requests/gone", "", approval("MacBook"), nil); status != http.StatusNotFound {
		t.Errorf("answer to nobody = %d, want 404", status)
	}
	app.requestSession(t)
	if status, _ := app.send(t, http.MethodPost, "/api/compression/requests/"+app.machines(t).Requests[0].ID, "", `{"isApproved": true}`, nil); status != http.StatusBadRequest {
		t.Errorf("approval without a name = %d, want 400", status)
	}
}

func TestMachinesAreTurnedAwayWhenTooManyWaitOrAskingIsOff(t *testing.T) {
	app := newWorkerApp(t)
	for range 3 {
		app.requestSession(t)
	}
	if status, _ := app.send(t, http.MethodPost, sessionPath, "", hostBody, nil); status != http.StatusTooManyRequests {
		t.Errorf("one more waiting = %d, want 429", status)
	}
	if status, _ := app.send(t, http.MethodPut, "/api/compression/requests", "", `{"acceptsRequests": false}`, nil); status != http.StatusNoContent {
		t.Fatalf("turn off = %d, want 204", status)
	}
	if listed := app.machines(t); listed.AcceptsRequests || len(listed.Requests) != 0 {
		t.Errorf("machines = %+v; want it off and nobody waiting", listed)
	}
	if status, _ := app.send(t, http.MethodPost, sessionPath, "", hostBody, nil); status != http.StatusForbidden {
		t.Errorf("asking while off = %d, want 403", status)
	}
}

func TestTheSourceGoesOnlyToTheClaimHoldingItAndResumes(t *testing.T) {
	app := newWorkerApp(t)
	token := app.connect(t, "mac-mini")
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

func TestTheWorkerScriptPointsBackAtTheServerItCameFrom(t *testing.T) {
	app := newWorkerApp(t)
	status, script := app.send(t, http.MethodGet, "/api/compression/worker.sh", "", "", nil)
	host := strings.TrimPrefix(app.server.URL, "http://")
	if status != http.StatusOK || !strings.Contains(string(script), "SERVER_URL='http://"+host+"'") ||
		!strings.Contains(string(script), "DOCKER_IMAGE='ghcr.io/vukiman1/udemy-studio:latest'") || strings.Contains(string(script), "__") {
		t.Errorf("script = %d, want it filled in with %s and the image:\n%.400s", status, host, script)
	}
	status, script = app.send(t, http.MethodGet, "/api/compression/worker.sh", "", "", map[string]string{"X-Forwarded-Proto": "https"})
	if status != http.StatusOK || !strings.Contains(string(script), "SERVER_URL='https://"+host+"'") {
		t.Errorf("script behind an https proxy = %d, want it to call back over https", status)
	}
	status, script = app.send(t, http.MethodGet, "/api/compression/worker.ps1", "", "", nil)
	if status != http.StatusOK || !strings.Contains(string(script), "$Server = 'http://"+host+"'") || strings.Contains(string(script), "__") {
		t.Errorf("script for Windows = %d, want it filled in with %s:\n%.400s", status, host, script)
	}
	// Windows PowerShell 5.1 may read it as another encoding.
	if strings.ContainsFunc(string(script), func(character rune) bool { return character > unicode.MaxASCII }) {
		t.Error("the script for Windows holds more than ASCII")
	}
}

func TestAMachineHearsOfANewerWorkerScriptOnly(t *testing.T) {
	app := newWorkerApp(t)
	for path, versionLine := range map[string]*regexp.Regexp{
		"/api/compression/worker.sh":  regexp.MustCompile(`(?m)^SCRIPT_VERSION='([0-9a-f]+)'$`),
		"/api/compression/worker.ps1": regexp.MustCompile(`(?m)^\$ScriptVersion = '([0-9a-f]+)'$`),
	} {
		_, script := app.send(t, http.MethodGet, path, "", "", nil)
		version := versionLine.FindSubmatch(script)
		if version == nil {
			t.Fatalf("%s names no version", path)
		}
		if status, _ := app.send(t, http.MethodGet, path, "", "", map[string]string{"If-None-Match": `"` + string(version[1]) + `"`}); status != http.StatusNotModified {
			t.Errorf("%s asked with its own version = %d, want 304", path, status)
		}
		if status, _ := app.send(t, http.MethodGet, path, "", "", map[string]string{"If-None-Match": `"0ld"`}); status != http.StatusOK {
			t.Errorf("%s asked with another version = %d, want the script", path, status)
		}
	}
}

func TestOneHomeCountsAsOneAddress(t *testing.T) {
	cases := map[string]string{
		"203.0.113.7":             "203.0.113.7",
		"::ffff:203.0.113.7":      "203.0.113.7",
		"2001:db8:1:2:aaaa::1":    "2001:db8:1:2::/64",
		"":                        "192.0.2.9",
		strings.Repeat("x", 9000): "192.0.2.9",
	}
	for header, want := range cases {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, sessionPath, nil)
		request.RemoteAddr = "192.0.2.9:5000"
		request.Header.Set(clientAddressHeader, header)
		if address := clientAddress(request); address != want {
			t.Errorf("clientAddress(%.30q) = %q, want %q", header, address, want)
		}
	}
}

func TestAServerThatDoesNotCompressRefusesMachines(t *testing.T) {
	handler := NewHandler(Deps{Logger: slog.New(slog.DiscardHandler), Frontend: fstest.MapFS{"index.html": {Data: []byte("app")}}})
	for _, path := range []string{joinPath, newMachinePath} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost"+path, nil))
		if recorder.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, recorder.Code)
		}
	}
}

func TestOneAddressGivesEachSystemItsJoinScript(t *testing.T) {
	app := newWorkerApp(t)
	const windowsAgent = "Mozilla/5.0 (Windows NT; Windows NT 10.0; en-US) WindowsPowerShell/5.1.26100.1"
	for agent, want := range map[string]string{"curl/8.7.1": "#!/usr/bin/env bash", windowsAgent: "$Server = '" + app.server.URL + "'"} {
		status, script := app.send(t, http.MethodGet, joinPath, "", "", map[string]string{"User-Agent": agent})
		if status != http.StatusOK || !strings.Contains(string(script), want) || !strings.Contains(string(script), app.server.URL) || strings.Contains(string(script), "__") {
			t.Errorf("%s got %d; want its own script, filled in:\n%.300s", agent, status, script)
		}
		isASCII := !strings.ContainsFunc(string(script), func(character rune) bool { return character > unicode.MaxASCII })
		if agent == windowsAgent && !isASCII {
			t.Error("the join script for Windows holds more than ASCII")
		}
	}
	status, page := app.send(t, http.MethodGet, newMachinePath, "", "", nil)
	if status != http.StatusOK || !strings.Contains(string(page), "irm "+app.server.URL+"/join | iex") || !strings.Contains(string(page), "curl -fsS "+app.server.URL+"/join | bash") {
		t.Errorf("page = %d; want both commands:\n%.300s", status, page)
	}
}

func TestTheWorkerScriptTakesOnlyAHostNameAndThisBuildsImage(t *testing.T) {
	for host, want := range map[string]bool{"homeserver:8765": true, "100.99.61.56:8765": true, "[fd7a::1]:8765": true, "evil'host": false, "a b": false} {
		if got := scriptHost.MatchString(host); got != want {
			t.Errorf("host %q accepted = %v, want %v", host, got, want)
		}
	}
	if tag := imageTag("c850926b1e4d2a5c0f9e8d7c6b5a4f3e2d1c0b9a"); tag != "sha-c850926" {
		t.Errorf("tag of a CI build = %q, want sha-c850926", tag)
	}
	if tag := imageTag("dev"); tag != "latest" {
		t.Errorf("tag of a local build = %q, want latest", tag)
	}
}

func TestStagedEncodesAreListedAndRefusedByTheirId(t *testing.T) {
	app := newWorkerApp(t)
	if status, body := app.send(t, http.MethodGet, "/api/compression/staged", "", "", nil); status != http.StatusOK || strings.TrimSpace(string(body)) != `{"videos":[]}` {
		t.Errorf("staged = %d %s; want none", status, body)
	}
	for _, change := range []string{"merge", "discard"} {
		status, body := app.send(t, http.MethodPost, "/api/compression/staged/"+change, "", `{"ids": ["gone"]}`, nil)
		if status != http.StatusOK || !strings.Contains(string(body), `"id":"gone"`) {
			t.Errorf("%s = %d %s; want the unknown one reported", change, status, body)
		}
	}
	if status, _ := app.send(t, http.MethodGet, "/api/compression/staged/gone/video", "", "", nil); status != http.StatusNotFound {
		t.Errorf("video of an unknown encode = %d, want 404", status)
	}
	app.connect(t, "MacBook")
	machine := app.machines(t).Machines[0].ID
	if status, _ := app.send(t, http.MethodPatch, "/api/compression/machines/"+machine, "", `{"mergesAutomatically": true}`, nil); status != http.StatusNoContent {
		t.Errorf("merge automatically = %d, want 204", status)
	}
	if _, body := app.send(t, http.MethodGet, "/api/compression/machines", "", "", nil); !strings.Contains(string(body), `"mergesAutomatically":true`) {
		t.Errorf("machines = %s; want the choice kept", body)
	}
}
