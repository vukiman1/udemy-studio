package httpapi

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
)

const (
	joinPath                = "/join"
	newMachinePath          = "/new"
	workerScriptPath        = apiPrefix + "compression/worker.sh"
	windowsWorkerScriptPath = apiPrefix + "compression/worker.ps1"
	// workerImage runs ffmpeg on a machine that has Docker but no ffmpeg; it is this app's own image.
	workerImage       = "ghcr.io/vukiman1/udemy-studio"
	workerImageLatest = "latest"
	serverURLMarker   = "__SERVER_URL__"
	imageMarker       = "__DOCKER_IMAGE__"
	versionMarker     = "__SCRIPT_VERSION__"
	shellContentType  = "text/x-shellscript; charset=utf-8"
	// PowerShell runs what it downloads only if that is text to it.
	powerShellContentType = "text/plain; charset=utf-8"
	pageContentType       = "text/html; charset=utf-8"
	powerShellAgent       = "PowerShell/"
)

var (
	//go:embed worker.sh
	workerScript string
	//go:embed worker.ps1
	windowsWorkerScript string
	//go:embed join.sh
	joinScript string
	//go:embed join.ps1
	windowsJoinScript string
	//go:embed new_machine.html
	newMachinePage string
)

var (
	// The Host header goes into the script inside single quotes, so it may hold only what a host and port can.
	scriptHost = regexp.MustCompile(`^[A-Za-z0-9.\-]+(:[0-9]+)?$|^\[[0-9A-Fa-f:.]+\](:[0-9]+)?$`)
	commitHash = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

func serveJoinScript(version string) http.HandlerFunc {
	unix := serveAddressed(joinScript, shellContentType, version)
	windows := serveAddressed(windowsJoinScript, powerShellContentType, version)
	return func(writer http.ResponseWriter, request *http.Request) {
		if strings.Contains(request.UserAgent(), powerShellAgent) {
			windows(writer, request)
			return
		}
		unix(writer, request)
	}
}

func refuseMachines(writer http.ResponseWriter, _ *http.Request) {
	writeProblem(writer, http.StatusNotFound, workersOffDetail)
}

// serveAddressed sends a script or page pointed back at the address it was fetched from. It is no secret.
func serveAddressed(template, contentType, version string) http.HandlerFunc {
	templateVersion := versionOf(template)
	entityTag := `"` + templateVersion + `"`
	return func(writer http.ResponseWriter, request *http.Request) {
		if !scriptHost.MatchString(request.Host) {
			writeProblem(writer, http.StatusBadRequest, "fetch this by the server's host name or IP address")
			return
		}
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("ETag", entityTag)
		if strings.TrimPrefix(request.Header.Get("If-None-Match"), "W/") == entityTag {
			writer.WriteHeader(http.StatusNotModified)
			return
		}
		scheme := "http"
		// A tunnel or proxy ends TLS before this server. Whoever forges the header only changes their own script.
		if request.TLS != nil || request.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		script := strings.NewReplacer(
			serverURLMarker, scheme+"://"+request.Host,
			imageMarker, workerImage+":"+imageTag(version),
			versionMarker, templateVersion,
		).Replace(template)
		writer.Header().Set("Content-Type", contentType)
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		//nolint:gosec // reason: the only request value in it is a Host checked against scriptHost, which leaves no character that means anything in HTML or a script
		_, _ = writer.Write([]byte(script))
	}
}

func versionOf(template string) string {
	sum := sha256.Sum256([]byte(template))
	return hex.EncodeToString(sum[:])
}

// imageTag is the image this server was built into: CI builds with the commit and tags the image sha-<7 characters>.
func imageTag(version string) string {
	if commitHash.MatchString(version) {
		return "sha-" + version[:7]
	}
	return workerImageLatest
}
