package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

const (
	// workerRoutesPrefix starts every route for machines helping with compression; they present the token of their session.
	workerRoutesPrefix  = apiPrefix + "compression/claims"
	sessionPath         = apiPrefix + "compression/session"
	maxSessionBodyBytes = 4 << 10
	compressionSource   = "GET " + workerRoutesPrefix + "/{claimId}/videos/{videoId}/source"
	bearerPrefix        = "Bearer "
	clientAddressHeader = "Cf-Connecting-Ip"
	homeNetworkBits     = 64
	workersOffDetail    = "compression is not available on this server"
)

var workerPaths = []string{sessionPath, joinPath, newMachinePath, workerScriptPath, windowsWorkerScriptPath}

type (
	machineKey struct{}
	tokenKey   struct{}
	addressKey struct{}
)

// requireMachineToken lets a machine reach the routes for helping machines only with a valid token, and passes on which
// machine it is. The token is all that protects them where a proxy lets these routes past its login, as Cloudflare Access can.
func requireMachineToken(compression *transcode.Service, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		isSession := request.URL.Path == sessionPath
		if !isSession && !strings.HasPrefix(request.URL.Path, workerRoutesPrefix) {
			next.ServeHTTP(writer, request)
			return
		}
		if compression == nil {
			writeProblem(writer, http.StatusNotFound, workersOffDetail)
			return
		}
		token, isBearer := strings.CutPrefix(request.Header.Get("Authorization"), bearerPrefix)
		if !isBearer {
			token = ""
		}
		if isSession {
			request.Body = http.MaxBytesReader(writer, request.Body, maxSessionBodyBytes)
			ctx := context.WithValue(request.Context(), tokenKey{}, token)
			next.ServeHTTP(writer, request.WithContext(context.WithValue(ctx, addressKey{}, clientAddress(request))))
			return
		}
		machine, err := compression.Authenticate(request.Context(), token)
		switch {
		case errors.Is(err, transcode.ErrBadToken):
			writeProblem(writer, http.StatusUnauthorized, err.Error())
		case err != nil:
			logger.Error("could not check a machine's token", "err", err)
			writeProblem(writer, http.StatusInternalServerError, "could not check the token")
		default:
			next.ServeHTTP(writer, request.WithContext(context.WithValue(request.Context(), machineKey{}, machine)))
		}
	})
}

func clientAddress(request *http.Request) string {
	address, err := netip.ParseAddr(request.Header.Get(clientAddressHeader))
	if err != nil {
		peer, _ := netip.ParseAddrPort(request.RemoteAddr)
		address = peer.Addr()
	}
	address = address.Unmap().WithZone("")
	if !address.Is6() {
		return address.String()
	}
	network, err := address.Prefix(homeNetworkBits)
	if err != nil {
		return address.String()
	}
	return network.String()
}

func isWorkerRoute(path string) bool {
	return strings.HasPrefix(path, workerRoutesPrefix) || slices.Contains(workerPaths, path)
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

func (server apiServer) RequestCompressionSession(ctx context.Context, request gen.RequestCompressionSessionRequestObject) (gen.RequestCompressionSessionResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.RequestCompressionSession404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	host := transcode.MachineHost{Name: request.Body.Name, OS: request.Body.Os, Cores: request.Body.Cores}
	if request.Body.Cpu != nil {
		host.CPU = *request.Body.Cpu
	}
	if request.Body.MemoryBytes != nil {
		host.MemoryBytes = *request.Body.MemoryBytes
	}
	use := transcode.HostUse{CPUPercent: request.Body.CpuPercent, FreeMemoryBytes: request.Body.FreeMemoryBytes}
	address, _ := ctx.Value(addressKey{}).(string)
	token, err := server.deps.Compression.RequestConnection(ctx, host, use, address)
	switch {
	case errors.Is(err, transcode.ErrRequestsOff):
		return gen.RequestCompressionSession403ApplicationProblemPlusJSONResponse{ForbiddenApplicationProblemPlusJSONResponse: forbidden(err)}, nil
	case errors.Is(err, transcode.ErrTooManyRequests):
		return gen.RequestCompressionSession429ApplicationProblemPlusJSONResponse{TooManyRequestsApplicationProblemPlusJSONResponse: tooManyRequests(err)}, nil
	case err != nil:
		return nil, err
	}
	return gen.RequestCompressionSession201JSONResponse{Token: token}, nil
}

func (server apiServer) GetCompressionSession(ctx context.Context, _ gen.GetCompressionSessionRequestObject) (gen.GetCompressionSessionResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.GetCompressionSession404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	state, name, err := server.deps.Compression.ConnectionState(ctx, presentedToken(ctx))
	if errors.Is(err, transcode.ErrBadToken) {
		return gen.GetCompressionSession401ApplicationProblemPlusJSONResponse{UnauthorizedApplicationProblemPlusJSONResponse: unauthorized(err)}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.GetCompressionSession200JSONResponse{State: gen.CompressionSessionStateState(state), MachineName: optional(name)}, nil
}

func (server apiServer) EndCompressionSession(ctx context.Context, _ gen.EndCompressionSessionRequestObject) (gen.EndCompressionSessionResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.EndCompressionSession404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	if err := server.deps.Compression.EndSession(ctx, presentedToken(ctx)); err != nil {
		return nil, err
	}
	return gen.EndCompressionSession204Response{}, nil
}

func presentedToken(ctx context.Context) string {
	token, _ := ctx.Value(tokenKey{}).(string)
	return token
}

func (server apiServer) ClaimCompressionVideos(ctx context.Context, request gen.ClaimCompressionVideosRequestObject) (gen.ClaimCompressionVideosResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ClaimCompressionVideos404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(workersOffDetail)}, nil
	}
	maxVideos := 0
	if request.Body.MaxVideos != nil {
		maxVideos = *request.Body.MaxVideos
	}
	machine, _ := ctx.Value(machineKey{}).(transcode.Machine)
	claim, ok, err := server.deps.Compression.Claim(ctx, machine, maxVideos)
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
	err := server.deps.Compression.Heartbeat(ctx, request.ClaimId, progress, reportedLoad(request.Body.Load))
	if errors.Is(err, transcode.ErrClaimGone) {
		return gen.HeartbeatCompressionClaim409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.HeartbeatCompressionClaim204Response{}, nil
}

func reportedLoad(load *gen.CompressionMachineLoad) *transcode.MachineLoad {
	if load == nil {
		return nil
	}
	reported := &transcode.MachineLoad{CPUPercent: load.CpuPercent, EncodePercent: load.EncodePercent, Celsius: load.Celsius}
	if load.ThermalState != nil {
		reported.Thermal = transcode.ThermalState(*load.ThermalState)
	}
	return reported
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
	// To the machine an encode waiting to be merged is a good one like any other.
	if outcome.Kind == transcode.RemoteStaged {
		outcome.Kind = transcode.RemoteCompressed
	}
	checkSeconds := outcome.CheckDuration.Seconds()
	response := gen.SubmitCompressionResult200JSONResponse{Outcome: gen.CompressionResultOutcome(outcome.Kind), CheckSeconds: &checkSeconds}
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
