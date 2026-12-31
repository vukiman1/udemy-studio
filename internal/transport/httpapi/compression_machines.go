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
	waiting, err := server.deps.Compression.Requests(ctx)
	if err != nil {
		return nil, err
	}
	accepts, err := server.deps.Compression.AcceptsRequests(ctx)
	if err != nil {
		return nil, err
	}
	machines := make([]gen.CompressionMachine, len(statuses))
	for position, status := range statuses {
		machines[position] = machineResponse(status)
	}
	requests := make([]gen.CompressionConnectionRequest, len(waiting))
	for position, request := range waiting {
		requests[position] = gen.CompressionConnectionRequest{
			Id: request.ID, RequestedAt: request.RequestedAt, KnownAs: optional(request.KnownAs), Host: hostResponse(request.Host),
			Use: gen.CompressionHostUse{CpuPercent: request.Use.CPUPercent, FreeMemoryBytes: request.Use.FreeMemoryBytes},
		}
	}
	return gen.ListCompressionMachines200JSONResponse{Machines: machines, Requests: requests, AcceptsRequests: accepts}, nil
}

func hostResponse(host transcode.MachineHost) gen.CompressionHost {
	response := gen.CompressionHost{Name: host.Name, Os: host.OS, Cpu: optional(host.CPU), Cores: host.Cores}
	if host.MemoryBytes > 0 {
		response.MemoryBytes = &host.MemoryBytes
	}
	return response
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
	if status.Host.Name != "" {
		host := hostResponse(status.Host)
		machine.Host = &host
	}
	if load := status.Load; load != nil {
		machine.Load = &gen.CompressionMachineLoad{CpuPercent: load.CPUPercent, EncodePercent: load.EncodePercent, Celsius: load.Celsius}
		if load.Thermal != "" {
			thermal := gen.CompressionMachineLoadThermalState(load.Thermal)
			machine.Load.ThermalState = &thermal
		}
	}
	return machine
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

func (server apiServer) SetCompressionRequests(ctx context.Context, request gen.SetCompressionRequestsRequestObject) (gen.SetCompressionRequestsResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.SetCompressionRequests503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	if err := server.deps.Compression.SetAcceptsRequests(ctx, request.Body.AcceptsRequests); err != nil {
		return nil, err
	}
	return gen.SetCompressionRequests204Response{}, nil
}

func (server apiServer) AnswerCompressionRequest(ctx context.Context, request gen.AnswerCompressionRequestRequestObject) (gen.AnswerCompressionRequestResponseObject, error) {
	if server.deps.Compression == nil {
		return gen.AnswerCompressionRequest503ApplicationProblemPlusJSONResponse{CompressionUnavailableApplicationProblemPlusJSONResponse: compressionUnavailable()}, nil
	}
	err := server.answerRequest(ctx, request.RequestId, *request.Body)
	if errors.Is(err, transcode.ErrBadMachineName) {
		return gen.AnswerCompressionRequest400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	}
	if errors.Is(err, transcode.ErrRequestGone) || errors.Is(err, transcode.ErrMachineNotFound) {
		return gen.AnswerCompressionRequest404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.AnswerCompressionRequest204Response{}, nil
}

func (server apiServer) answerRequest(ctx context.Context, requestID string, answer gen.CompressionRequestAnswer) error {
	if !answer.IsApproved {
		return server.deps.Compression.RejectRequest(ctx, requestID)
	}
	name := ""
	if answer.Name != nil {
		name = *answer.Name
	}
	return server.deps.Compression.ApproveRequest(ctx, requestID, name)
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
