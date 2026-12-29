package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

const (
	// workerRoutesPrefix starts every route for machines helping with compression; they present the worker token.
	workerRoutesPrefix  = apiPrefix + "compression/claims"
	compressionSource   = "GET " + workerRoutesPrefix + "/{claimId}/videos/{videoId}/source"
	bearerPrefix        = "Bearer "
	maxWorkerNameLength = 64
	workersOffDetail    = "no machine may help with compression until a worker token is made"
	workerTokenDetail   = "the worker token is missing or not the current one"
)

// requireWorkerToken lets a machine reach the routes for helping machines only with the current worker token. The token is
// all that protects them where a proxy lets these routes past its login, as Cloudflare Access can.
func requireWorkerToken(compression *transcode.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !strings.HasPrefix(request.URL.Path, workerRoutesPrefix) {
			next.ServeHTTP(writer, request)
			return
		}
		if compression == nil {
			writeProblem(writer, http.StatusNotFound, workersOffDetail)
			return
		}
		token, hasToken := strings.CutPrefix(request.Header.Get("Authorization"), bearerPrefix)
		enabled, valid, err := compression.CheckWorkerToken(request.Context(), token)
		switch {
		case err != nil:
			writeProblem(writer, http.StatusInternalServerError, "could not check the worker token")
		case !enabled:
			writeProblem(writer, http.StatusNotFound, workersOffDetail)
		case !hasToken || !valid:
			writeProblem(writer, http.StatusUnauthorized, workerTokenDetail)
		default:
			next.ServeHTTP(writer, request)
		}
	})
}

func isWorkerRoute(path string) bool {
	return strings.HasPrefix(path, workerRoutesPrefix) || path == workerScriptPath
}

// serveCompressionSource sends a helping machine the original of a video its claim holds, with Range support.
func (files libraryFiles) serveCompressionSource(compression *transcode.Service) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		path, err := compression.SourcePath(request.Context(), request.PathValue("claimId"), request.PathValue("videoId"))
		switch {
		case errors.Is(err, transcode.ErrVideoNotFound):
			writeProblem(writer, http.StatusNotFound, err.Error())
		case errors.Is(err, transcode.ErrNotLeased):
			writeProblem(writer, http.StatusConflict, err.Error())
		case err != nil:
			files.logger.Error("compression source unavailable", "err", err)
			writeProblem(writer, http.StatusInternalServerError, "could not look up the lease")
		default:
			files.serve(writer, request, path, http.Header{"Content-Type": {videoContentType}, "Cache-Control": {"private, no-store"}})
		}
	}
}

func (server apiServer) CreateCompressionWorkerToken(ctx context.Context, _ gen.CreateCompressionWorkerTokenRequestObject) (gen.CreateCompressionWorkerTokenResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.CreateCompressionWorkerToken503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	token, err := server.deps.Compression.NewWorkerToken(ctx)
	if err != nil {
		return nil, err
	}
	return gen.CreateCompressionWorkerToken201JSONResponse{Token: token}, nil
}

func (server apiServer) ListCompressionWorkers(ctx context.Context, _ gen.ListCompressionWorkersRequestObject) (gen.ListCompressionWorkersResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ListCompressionWorkers503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	statuses, isEnabled, err := server.deps.Compression.Workers(ctx)
	if err != nil {
		return nil, err
	}
	workers := make([]gen.CompressionWorkerStatus, len(statuses))
	for position, status := range statuses {
		videos := make([]gen.CompressionWorkerVideo, len(status.Videos))
		for index, video := range status.Videos {
			videos[index] = gen.CompressionWorkerVideo{
				CourseId: video.CourseID, Chapter: video.Chapter, LectureTitle: video.LectureTitle,
				State:          gen.CompressionWorkerVideoState(video.State),
				EncodedSeconds: video.Encoded.Seconds(), LengthSeconds: video.Length.Seconds(),
			}
		}
		workers[position] = gen.CompressionWorkerStatus{
			Name: status.Name, IsOnline: status.IsOnline, LastSeenAt: status.LastSeen, Finished: status.Finished, Videos: videos,
		}
	}
	return gen.ListCompressionWorkers200JSONResponse{IsEnabled: isEnabled, Workers: workers}, nil
}

func (server apiServer) ClaimCompressionVideos(ctx context.Context, request gen.ClaimCompressionVideosRequestObject) (gen.ClaimCompressionVideosResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ClaimCompressionVideos404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	worker := transcode.Worker{Name: strings.TrimSpace(request.Body.Worker.Name)}
	if worker.Name == "" || len(worker.Name) > maxWorkerNameLength || worker.Name == transcode.ServerWorker {
		return gen.ClaimCompressionVideos400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(errBadWorkerName)}, nil
	}
	if request.Body.Worker.Os != nil {
		worker.OS = *request.Body.Worker.Os
	}
	if request.Body.Worker.Cores != nil {
		worker.Cores = *request.Body.Worker.Cores
	}
	maxVideos := 0
	if request.Body.MaxVideos != nil {
		maxVideos = *request.Body.MaxVideos
	}
	claim, ok, err := server.deps.Compression.Claim(ctx, worker, maxVideos)
	if err != nil {
		return nil, err
	}
	if !ok {
		return gen.ClaimCompressionVideos204Response{}, nil
	}
	videos := make([]gen.CompressionClaimedVideo, len(claim.Videos))
	for position, video := range claim.Videos {
		videos[position] = gen.CompressionClaimedVideo{
			Id: video.LectureID, Chapter: video.Chapter, LectureTitle: video.LectureTitle,
			SizeBytes: video.SizeBytes, DurationSeconds: video.Duration.Seconds(),
		}
	}
	return gen.ClaimCompressionVideos200JSONResponse{
		ClaimId:          claim.ID,
		HeartbeatSeconds: int(transcode.HeartbeatEvery.Seconds()),
		FfmpegArgs:       claim.EncodeArguments,
		Videos:           videos,
	}, nil
}

var errBadWorkerName = errors.New("worker.name must be 1 to 64 characters and not \"server\"")

func (server apiServer) HeartbeatCompressionClaim(ctx context.Context, request gen.HeartbeatCompressionClaimRequestObject) (gen.HeartbeatCompressionClaimResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.HeartbeatCompressionClaim404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	progress := make([]transcode.VideoProgress, len(request.Body.Videos))
	for position, video := range request.Body.Videos {
		progress[position] = transcode.VideoProgress{LectureID: video.Id, State: transcode.VideoState(video.State)}
		if video.EncodedSeconds != nil {
			progress[position].Encoded = time.Duration(*video.EncodedSeconds * float64(time.Second))
		}
	}
	err := server.deps.Compression.Heartbeat(ctx, request.ClaimId, progress)
	if errors.Is(err, transcode.ErrClaimGone) {
		return gen.HeartbeatCompressionClaim409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.HeartbeatCompressionClaim204Response{}, nil
}

var errBadUploadRange = errors.New("X-Upload-Offset must be inside the X-Upload-Length")

func (server apiServer) SubmitCompressionResult(ctx context.Context, request gen.SubmitCompressionResultRequestObject) (gen.SubmitCompressionResultResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.SubmitCompressionResult404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	upload := transcode.Upload{Body: request.Body, SHA256: request.Params.XContentSHA256}
	if request.Params.XUploadOffset != nil {
		upload.Offset = *request.Params.XUploadOffset
	}
	if request.Params.XUploadLength != nil {
		upload.Total = *request.Params.XUploadLength
	}
	if upload.Offset < 0 || upload.Total < 0 || (upload.Offset > 0 && upload.Offset >= upload.Total) {
		return gen.SubmitCompressionResult400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(errBadUploadRange)}, nil
	}
	outcome, err := server.deps.Compression.AcceptResult(ctx, request.ClaimId, request.VideoId, upload)
	switch {
	case errors.Is(err, transcode.ErrVideoNotFound):
		return gen.SubmitCompressionResult404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, transcode.ErrNotLeased):
		return gen.SubmitCompressionResult409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case errors.Is(err, transcode.ErrUploadDamaged), errors.Is(err, transcode.ErrUploadOutOfOrder):
		return gen.SubmitCompressionResult400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case err != nil:
		return nil, err
	case outcome.Kind == transcode.RemoteIncomplete:
		return gen.SubmitCompressionResult202Response{}, nil
	}
	response := gen.SubmitCompressionResult200JSONResponse{Outcome: gen.CompressionResultOutcome(outcome.Kind)}
	if outcome.Reason != "" {
		response.Reason = &outcome.Reason
	}
	return response, nil
}

func (server apiServer) ReportCompressionFailure(ctx context.Context, request gen.ReportCompressionFailureRequestObject) (gen.ReportCompressionFailureResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ReportCompressionFailure404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	err := server.deps.Compression.ReportFailure(ctx, request.ClaimId, request.VideoId, request.Body.Reason)
	switch {
	case errors.Is(err, transcode.ErrVideoNotFound):
		return gen.ReportCompressionFailure404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, transcode.ErrNotLeased):
		return gen.ReportCompressionFailure409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case err != nil:
		return nil, err
	}
	return gen.ReportCompressionFailure204Response{}, nil
}

func (server apiServer) ReleaseCompressionClaim(ctx context.Context, request gen.ReleaseCompressionClaimRequestObject) (gen.ReleaseCompressionClaimResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ReleaseCompressionClaim404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	if err := server.deps.Compression.ReleaseClaim(ctx, request.ClaimId); err != nil {
		return nil, err
	}
	return gen.ReleaseCompressionClaim204Response{}, nil
}
