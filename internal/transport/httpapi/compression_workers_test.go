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

// addMachine adds a machine and returns its ID.
func (app workerApp) addMachine(t *testing.T, name string) string {
	t.Helper()
	status, body := app.send(t, http.MethodPost, "/api/compression/machines", "", `{"name": "`+name+`"}`, nil)
	var machine struct{ ID string }
	if err := json.Unmarshal(body, &machine); err != nil || status != http.StatusCreated || machine.ID == "" {
		t.Fatalf("add machine = %d, %s, %v", status, body, err)
	}
	return machine.ID
}

type listedMachine struct {
	Name       string
	IsOnline   bool
	LastSeenAt *time.Time
	Request    *struct {
		ID   string
		Host struct {
			Name  string
			Cores int
		}
	}
}

func (app workerApp) machines(t *testing.T) []listedMachine {
	t.Helper()
	status, body := app.send(t, http.MethodGet, "/api/compression/machines", "", "", nil)
	var listed struct{ Machines []listedMachine }
	if err := json.Unmarshal(body, &listed); err != nil || status != http.StatusOK {
		t.Fatalf("machines = %d %s, %v", status, body, err)
	}
	return listed.Machines
}

func (app workerApp) makeCommand(t *testing.T, machineID string) string {
	t.Helper()
	status, body := app.send(t, http.MethodPost, "/api/compression/machines/"+machineID+"/command", "", "", nil)
	return createdToken(t, status, body)
}

const hostBody = `{"name": "Ans-Laptop", "os": "darwin", "cores": 10}`

func (app workerApp) requestSession(t *testing.T, machineID string) string {
	t.Helper()
	status, body := app.send(t, http.MethodPost, sessionPath, app.makeCommand(t, machineID), hostBody, nil)
	return createdToken(t, status, body)
}

func createdToken(t *testing.T, status int, body []byte) string {
	t.Helper()
	var created struct{ Token string }
	if err := json.Unmarshal(body, &created); err != nil || status != http.StatusCreated || created.Token == "" {
		t.Fatalf("token = %d, %s, %v", status, body, err)
	}
	return created.Token
}

func (app workerApp) answerRequest(t *testing.T, answer string) {
	t.Helper()
	for _, machine := range app.machines(t) {
		if machine.Request == nil {
			continue
		}
		if status, body := app.send(t, http.MethodPost, "/api/compression/requests/"+machine.Request.ID, "", `{"isApproved": `+answer+`}`, nil); status != http.StatusNoContent {
			t.Fatalf("answer = %d %s", status, body)
		}
		return
	}
	t.Fatal("no machine waits to be let in")
}

func (app workerApp) connect(t *testing.T, machineID string) string {
	t.Helper()
	token := app.requestSession(t, machineID)
	app.answerRequest(t, "true")
	return token
}

func TestOnlyAnApprovedSessionReachesTheWorkerRoutes(t *testing.T) {
	app := newWorkerApp(t)
	laptop, mini := app.addMachine(t, "MacBook"), app.addMachine(t, "mac-mini")
	approved, other := app.connect(t, laptop), app.connect(t, mini)
	rejected := app.requestSession(t, laptop)
	app.answerRequest(t, "false")
	unused := app.makeCommand(t, mini)
	waiting := app.requestSession(t, laptop)

	cases := []struct {
		name    string
		token   string
		headers map[string]string
		want    int
	}{
		{name: "no token", want: http.StatusUnauthorized},
		{name: "without Bearer", headers: map[string]string{"Authorization": other}, want: http.StatusUnauthorized},
		{name: "a command not run yet", token: unused, want: http.StatusUnauthorized},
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
	if status, _ := app.send(t, http.MethodDelete, "/api/compression/machines/"+laptop, "", "", nil); status != http.StatusNoContent {
		t.Fatalf("remove = %d, want 204", status)
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/claims", approved, `{}`, nil); status != http.StatusUnauthorized {
		t.Errorf("claim of a removed machine = %d, want 401", status)
	}
	if machines := app.machines(t); len(machines) != 1 || machines[0].Name != "mac-mini" || machines[0].IsOnline || machines[0].LastSeenAt == nil {
		t.Errorf("machines = %+v; want only mac-mini, offline", machines)
	}
}

func TestAWaitingMachineAsksWhetherItWasLetIn(t *testing.T) {
	app := newWorkerApp(t)
	laptop := app.addMachine(t, "MacBook")
	for answer, want := range map[string]string{"true": "approved", "false": "rejected"} {
		token := app.requestSession(t, laptop)
		if status, body := app.send(t, http.MethodGet, sessionPath, token, "", nil); status != http.StatusOK || !strings.Contains(string(body), `"waiting"`) {
			t.Errorf("before the answer = %d %s, want waiting", status, body)
		}
		if request := app.machines(t)[0].Request; request == nil || request.Host.Name != "Ans-Laptop" || request.Host.Cores != 10 {
			t.Errorf("request = %+v; want the computer that asks", request)
		}
		app.answerRequest(t, answer)
		if status, body := app.send(t, http.MethodGet, sessionPath, token, "", nil); status != http.StatusOK || !strings.Contains(string(body), `"`+want+`"`) {
			t.Errorf("after the answer = %d %s, want %s", status, body, want)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if status, _ := app.send(t, method, sessionPath, "made up", hostBody, nil); status != http.StatusUnauthorized {
			t.Errorf("%s with a made up token = %d, want 401", method, status)
		}
	}
	oversized := `{"name": "` + strings.Repeat("x", maxSessionBodyBytes) + `", "os": "darwin", "cores": 10}`
	if status, _ := app.send(t, http.MethodPost, sessionPath, app.makeCommand(t, laptop), oversized, nil); status != http.StatusBadRequest {
		t.Errorf("an oversized request = %d, want 400", status)
	}
	if status, _ := app.send(t, http.MethodPost, "/api/compression/requests/gone", "", `{"isApproved": true}`, nil); status != http.StatusNotFound {
		t.Errorf("answer to nobody = %d, want 404", status)
	}
}

func TestAddingAMachineRefusesABadOrTakenName(t *testing.T) {
	app := newWorkerApp(t)
	app.addMachine(t, "MacBook")
	for name, want := range map[string]int{"macbook": http.StatusConflict, " ": http.StatusBadRequest, "server": http.StatusBadRequest} {
		if status, _ := app.send(t, http.MethodPost, "/api/compression/machines", "", `{"name": "`+name+`"}`, nil); status != want {
			t.Errorf("add %q = %d, want %d", name, status, want)
		}
	}
	for _, path := range []string{"/api/compression/machines/gone", "/api/compression/machines/gone/command"} {
		method := http.MethodDelete
		if strings.HasSuffix(path, "command") {
			method = http.MethodPost
		}
		if status, _ := app.send(t, method, path, "", "", nil); status != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", method, path, status)
		}
	}
}

func TestTheSourceGoesOnlyToTheClaimHoldingItAndResumes(t *testing.T) {
	app := newWorkerApp(t)
	token := app.connect(t, app.addMachine(t, "mac-mini"))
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
	machine := app.addMachine(t, "MacBook")
	if status, _ := app.send(t, http.MethodPatch, "/api/compression/machines/"+machine, "", `{"mergesAutomatically": true}`, nil); status != http.StatusNoContent {
		t.Errorf("merge automatically = %d, want 204", status)
	}
	if _, body := app.send(t, http.MethodGet, "/api/compression/machines", "", "", nil); !strings.Contains(string(body), `"mergesAutomatically":true`) {
		t.Errorf("machines = %s; want the choice kept", body)
	}
}
