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
	statuses, err := server.deps.Compression.Machines(ctx)
	if err != nil {
		return nil, err
	}
	machines := make([]gen.CompressionMachine, len(statuses))
	for position, status := range statuses {
		machines[position] = machineResponse(status)
	}
	return gen.ListCompressionMachines200JSONResponse{Machines: machines}, nil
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
		Id: status.ID, Name: status.Name, MergesAutomatically: status.MergesAutomatically, IsOnline: status.IsOnline,
		Finished: status.Totals.Videos, BytesBefore: status.Totals.BytesBefore, BytesAfter: status.Totals.BytesAfter, Videos: videos,
	}
	if !status.LastSeen.IsZero() {
		machine.LastSeenAt = &status.LastSeen
	}
	if status.Command != "" {
		command := gen.CompressionMachineCommand(status.Command)
		machine.Command = &command
	}
	if request := status.Request; request != nil {
		machine.Request = &gen.CompressionConnectionRequest{
			Id: request.ID, RequestedAt: request.RequestedAt,
			Host: gen.CompressionHost{Name: request.Host.Name, Os: request.Host.OS, Cores: request.Host.Cores},
		}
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

func (server apiServer) CreateCompressionMachineCommand(ctx context.Context, request gen.CreateCompressionMachineCommandRequestObject) (gen.CreateCompressionMachineCommandResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.CreateCompressionMachineCommand503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	token, err := server.deps.Compression.NewCommand(ctx, request.MachineId)
	if errors.Is(err, transcode.ErrMachineNotFound) {
		return gen.CreateCompressionMachineCommand404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.CreateCompressionMachineCommand201JSONResponse{Token: token, ExpiresInSeconds: int(transcode.CommandLifetime.Seconds())}, nil
}

func (server apiServer) AnswerCompressionRequest(ctx context.Context, request gen.AnswerCompressionRequestRequestObject) (gen.AnswerCompressionRequestResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.AnswerCompressionRequest503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	answer := server.deps.Compression.RejectRequest
	if request.Body.IsApproved {
		answer = server.deps.Compression.ApproveRequest
	}
	err := answer(ctx, request.RequestId)
	if errors.Is(err, transcode.ErrRequestGone) || errors.Is(err, transcode.ErrMachineNotFound) {
		return gen.AnswerCompressionRequest404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.AnswerCompressionRequest204Response{}, nil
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
