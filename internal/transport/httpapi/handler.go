package httpapi

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/download"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/llm"
	"github.com/vukiman1/udemy-studio/internal/login"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/objectstore"
	"github.com/vukiman1/udemy-studio/internal/progress"
	"github.com/vukiman1/udemy-studio/internal/publish"
	"github.com/vukiman1/udemy-studio/internal/savedcourse"
	"github.com/vukiman1/udemy-studio/internal/search"
	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/translate"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

type MediaLinks interface {
	Link(ctx context.Context, filePath, contentDisposition string) (string, error)
}

type CoursePreviewer interface {
	Preview(ctx context.Context, courseURL string) (download.Preview, error)
}

type Deps struct {
	Version     string
	Frontend    fs.FS
	Catalog     *library.Catalog
	Media       fs.FS
	MediaLinks  MediaLinks
	SyncLibrary func(ctx context.Context) error
	IsCloud     bool
	Progress    *progress.Service
	Search      *search.Service
	Notes       *notes.Service
	// Compression is nil when ffmpeg or ffprobe is missing.
	Compression    *transcode.Service
	Translation    *translate.Queue
	AI             *llm.Service
	Storage        *objectstore.Service
	Google         *googleaccount.Service
	LearningBackup *learningbackup.Service
	Archive        *archive.Service
	Publish        *publish.Service
	Login          *login.Service
	Jobs           *jobs.Manager
	// Previewer and SavedCourses are nil with Jobs, when downloads cannot run.
	Previewer    CoursePreviewer
	SavedCourses *savedcourse.Service
	Logger       *slog.Logger
	// PublicHosts are the lowercase hostnames the app is also reached by, such as a tunnel's, besides localhost and IPs.
	PublicHosts []string
}

func NewHandler(deps Deps) http.Handler {
	mux := http.NewServeMux()
	api := apiServer{deps: deps}
	gen.HandlerWithOptions(gen.NewStrictHandlerWithOptions(api, nil, strictErrorHandlers(deps.Logger)), gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		ErrorHandlerFunc: writeBadRequestProblem,
	})

	files := libraryFiles{catalog: deps.Catalog, media: deps.Media, links: deps.MediaLinks, logger: deps.Logger, archive: deps.Archive}
	mux.HandleFunc("GET "+mediaPrefix+"{lectureId}", files.serveVideo)
	mux.HandleFunc("GET "+articlesPrefix+"{lectureId}", files.serveArticle)
	mux.HandleFunc("GET "+attachmentsPrefix+"{attachmentId}", files.serveAttachment)
	mux.HandleFunc("GET "+coversPrefix+"{courseId}", files.serveCover)
	mux.HandleFunc("GET "+thumbnailsPrefix+"{lectureId}/{fileName}", files.serveThumbnails)
	mux.HandleFunc("GET "+jobEventsPath, jobEventStream{jobs: deps.Jobs}.serve)
	if deps.Compression != nil {
		mux.HandleFunc(compressionSource, files.serveCompressionSource(deps.Compression))
		mux.HandleFunc(stagedVideoRoute, files.serveStagedVideo(deps.Compression))
		mux.HandleFunc("GET "+workerScriptPath, serveAddressed(workerScript, shellContentType, deps.Version))
		mux.HandleFunc("GET "+windowsWorkerScriptPath, serveAddressed(windowsWorkerScript, powerShellContentType, deps.Version))
		mux.HandleFunc("GET "+joinPath, serveJoinScript(deps.Version))
		mux.HandleFunc("GET "+newMachinePath, serveAddressed(newMachinePage, pageContentType, deps.Version))
	} else {
		mux.HandleFunc("GET "+joinPath, refuseMachines)
		mux.HandleFunc("GET "+newMachinePath, refuseMachines)
	}

	if deps.Frontend != nil {
		mux.Handle("GET /", spaHandler(deps.Frontend))
	}
	handler := requireMachineToken(deps.Compression, deps.Logger, mux)
	if deps.IsCloud {
		handler = RejectLibraryOnlyRoutes(handler)
	}
	return RejectForeignHosts(deps.PublicHosts, RejectCrossSiteWrites(handler))
}

type apiServer struct {
	deps Deps
}
