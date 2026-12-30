package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

const stagedVideoRoute = "GET " + apiPrefix + "compression/staged/{stagedId}/video"

func (server apiServer) ListStagedCompressions(ctx context.Context, _ gen.ListStagedCompressionsRequestObject) (gen.ListStagedCompressionsResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ListStagedCompressions503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	staged, err := server.deps.Compression.StagedVideos(ctx)
	if err != nil {
		return nil, err
	}
	videos := make([]gen.CompressionStagedVideo, len(staged))
	for position, video := range staged {
		videos[position] = gen.CompressionStagedVideo{
			Id: video.ID, MachineName: video.Worker, Chapter: video.Chapter, LectureTitle: video.LectureTitle,
			StagedAt: video.At, BytesBefore: video.SourceSize, BytesAfter: video.BytesAfter,
			CourseTitle: optional(video.CourseTitle), LectureId: optional(video.LectureID), Problem: optional(video.Problem),
		}
	}
	return gen.ListStagedCompressions200JSONResponse{Videos: videos}, nil
}

// optional leaves an empty string out of a response.
func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func (server apiServer) MergeStagedCompressions(ctx context.Context, request gen.MergeStagedCompressionsRequestObject) (gen.MergeStagedCompressionsResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.MergeStagedCompressions503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	return gen.MergeStagedCompressions200JSONResponse(stagedResult(server.deps.Compression.Merge(ctx, request.Body.Ids))), nil
}

func (server apiServer) DiscardStagedCompressions(ctx context.Context, request gen.DiscardStagedCompressionsRequestObject) (gen.DiscardStagedCompressionsResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.DiscardStagedCompressions503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	return gen.DiscardStagedCompressions200JSONResponse(stagedResult(server.deps.Compression.Discard(ctx, request.Body.Ids))), nil
}

func stagedResult(failures []transcode.StagedFailure) gen.CompressionStagedResult {
	result := gen.CompressionStagedResult{}
	result.Failures = make([]struct {
		Id     string `json:"id"`
		Reason string `json:"reason"`
	}, len(failures))
	for position, failure := range failures {
		result.Failures[position].Id, result.Failures[position].Reason = failure.ID, failure.Reason
	}
	return result
}

// serveStagedVideo plays an encode waiting to be merged.
func (files libraryFiles) serveStagedVideo(compression *transcode.Service) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		path, err := compression.StagedPath(request.Context(), request.PathValue("stagedId"))
		switch {
		case errors.Is(err, transcode.ErrStagedNotFound):
			writeProblem(writer, http.StatusNotFound, err.Error())
		case err != nil:
			files.logger.Error("staged encode unavailable", "err", err)
			writeProblem(writer, http.StatusInternalServerError, "could not look up the encode")
		default:
			files.serve(writer, request, path, http.Header{"Content-Type": {videoContentType}, "Cache-Control": {"private, no-store"}})
		}
	}
}
