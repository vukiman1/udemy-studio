package httpapi

import (
	_ "embed"
	"net/http"
	"regexp"
	"strings"
)

const (
	workerScriptPath        = apiPrefix + "compression/worker.sh"
	windowsWorkerScriptPath = apiPrefix + "compression/worker.ps1"
	// workerImage runs ffmpeg on a machine that has Docker but no ffmpeg; it is this app's own image.
	workerImage       = "ghcr.io/vukiman1/udemy-studio"
	workerImageLatest = "latest"
	serverURLMarker   = "__SERVER_URL__"
	imageMarker       = "__DOCKER_IMAGE__"
	shellContentType  = "text/x-shellscript; charset=utf-8"
	// PowerShell runs what it downloads only if that is text to it.
	powerShellContentType = "text/plain; charset=utf-8"
)

var (
	//go:embed worker.sh
	workerScript string
	//go:embed worker.ps1
	windowsWorkerScript string
)

var (
	// The Host header goes into the script inside single quotes, so it may hold only what a host and port can.
	scriptHost = regexp.MustCompile(`^[A-Za-z0-9.\-]+(:[0-9]+)?$|^\[[0-9A-Fa-f:.]+\](:[0-9]+)?$`)
	commitHash = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// serveWorkerScript sends the script a machine runs to help with compression, pointed back at the address it was
// fetched from. It is no secret.
func serveWorkerScript(template, contentType, version string) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if !scriptHost.MatchString(request.Host) {
			writeProblem(writer, http.StatusBadRequest, "fetch the script by the server's host name or IP address")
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
		).Replace(template)
		writer.Header().Set("Content-Type", contentType)
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		//nolint:gosec // reason: the only request value in it is a Host checked against scriptHost, and it is served as plain text or a shell script, never HTML
		_, _ = writer.Write([]byte(script))
	}
}

// imageTag is the image this server was built into: CI builds with the commit and tags the image sha-<7 characters>.
func imageTag(version string) string {
	if commitHash.MatchString(version) {
		return "sha-" + version[:7]
	}
	return workerImageLatest
}
