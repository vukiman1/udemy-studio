package httpapi

import (
	"context"
	"errors"

	"github.com/vukiman1/udemy-studio/internal/transcode"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

func (server apiServer) ListCompressionMachines(ctx context.Context, _ gen.ListCompressionMachinesRequestObject) (gen.ListCompressionMachinesResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ListCompressionMachines503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	statuses, hasSharedToken, err := server.deps.Compression.Machines(ctx)
	if err != nil {
		return nil, err
	}
	machines := make([]gen.CompressionMachine, len(statuses))
	for position, status := range statuses {
		machines[position] = machineResponse(status)
	}
	return gen.ListCompressionMachines200JSONResponse{HasSharedToken: hasSharedToken, Machines: machines}, nil
}

func machineResponse(status transcode.MachineStatus) gen.CompressionMachine {
	videos := make([]gen.CompressionMachineVideo, len(status.Videos))
	for index, video := range status.Videos {
		videos[index] = gen.CompressionMachineVideo{
			CourseId: video.CourseID, Chapter: video.Chapter, LectureTitle: video.LectureTitle,
			State:          gen.CompressionMachineVideoState(video.State),
			EncodedSeconds: video.Encoded.Seconds(), LengthSeconds: video.Length.Seconds(),
		}
	}
	machine := gen.CompressionMachine{
		Id: status.ID, Name: status.Name, HasToken: status.HasToken, MergesAutomatically: status.MergesAutomatically, IsOnline: status.IsOnline,
		Finished: status.Totals.Videos, BytesBefore: status.Totals.BytesBefore, BytesAfter: status.Totals.BytesAfter, Videos: videos,
	}
	if !status.LastSeen.IsZero() {
		machine.LastSeenAt = &status.LastSeen
	}
	return machine
}

func (server apiServer) AddCompressionMachine(ctx context.Context, request gen.AddCompressionMachineRequestObject) (gen.AddCompressionMachineResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.AddCompressionMachine503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	machine, err := server.deps.Compression.AddMachine(ctx, request.Body.Name)
	switch {
	case errors.Is(err, transcode.ErrBadMachineName):
		return gen.AddCompressionMachine400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case errors.Is(err, transcode.ErrMachineExists):
		return gen.AddCompressionMachine409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case err != nil:
		return nil, err
	}
	return gen.AddCompressionMachine201JSONResponse(machineResponse(transcode.MachineStatus{Machine: machine})), nil
}

func (server apiServer) UpdateCompressionMachine(ctx context.Context, request gen.UpdateCompressionMachineRequestObject) (gen.UpdateCompressionMachineResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.UpdateCompressionMachine503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	err := server.deps.Compression.SetMachineMerging(ctx, request.MachineId, request.Body.MergesAutomatically)
	if errors.Is(err, transcode.ErrMachineNotFound) {
		return gen.UpdateCompressionMachine404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.UpdateCompressionMachine204Response{}, nil
}

func (server apiServer) RemoveCompressionMachine(ctx context.Context, request gen.RemoveCompressionMachineRequestObject) (gen.RemoveCompressionMachineResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.RemoveCompressionMachine503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	err := server.deps.Compression.RemoveMachine(ctx, request.MachineId)
	if errors.Is(err, transcode.ErrMachineNotFound) {
		return gen.RemoveCompressionMachine404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.RemoveCompressionMachine204Response{}, nil
}

func (server apiServer) CreateCompressionMachineToken(ctx context.Context, request gen.CreateCompressionMachineTokenRequestObject) (gen.CreateCompressionMachineTokenResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.CreateCompressionMachineToken503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	token, err := server.deps.Compression.NewMachineToken(ctx, request.MachineId)
	if errors.Is(err, transcode.ErrMachineNotFound) {
		return gen.CreateCompressionMachineToken404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.CreateCompressionMachineToken201JSONResponse{Token: token}, nil
}

func (server apiServer) DeleteCompressionSharedToken(ctx context.Context, _ gen.DeleteCompressionSharedTokenRequestObject) (gen.DeleteCompressionSharedTokenResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.DeleteCompressionSharedToken503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	if err := server.deps.Compression.ForgetSharedToken(ctx); err != nil {
		return nil, err
	}
	return gen.DeleteCompressionSharedToken204Response{}, nil
}

func (server apiServer) ListCompressionMachineEvents(ctx context.Context, request gen.ListCompressionMachineEventsRequestObject) (gen.ListCompressionMachineEventsResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.ListCompressionMachineEvents503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	listed, err := server.deps.Compression.MachineEvents(ctx, request.Params.Machine)
	if err != nil {
		return nil, err
	}
	events := make([]gen.CompressionMachineEvent, len(listed))
	for position, event := range listed {
		events[position] = gen.CompressionMachineEvent{
			At: event.At, Kind: gen.CompressionMachineEventKind(event.Kind), Videos: event.Videos,
			BytesBefore: event.BytesBefore, BytesAfter: event.BytesAfter,
			LectureTitle: optional(event.LectureTitle), Reason: optional(event.Reason),
		}
	}
	return gen.ListCompressionMachineEvents200JSONResponse{Events: events}, nil
}
