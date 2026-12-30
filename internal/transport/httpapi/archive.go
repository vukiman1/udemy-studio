package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

func (server apiServer) ListArchivedCourses(ctx context.Context, _ gen.ListArchivedCoursesRequestObject) (gen.ListArchivedCoursesResponseObject, error) {
	summaries, err := server.deps.Archive.Archived(ctx)
	if err != nil {
		return nil, err
	}
	courses := make(gen.ListArchivedCourses200JSONResponse, len(summaries))
	for position, summary := range summaries {
		courses[position] = gen.ArchivedCourse{
			CourseId:         summary.CourseID,
			ArchivedChapters: summary.ArchivedChapters,
			TotalChapters:    summary.TotalChapters,
			Changed:          summary.HasChanges,
			Title:            summary.Title,
			SizeBytes:        summary.SizeBytes,
			AwayChapters:     summary.AwayChapters,
			IsHere:           summary.IsHere,
		}
		if summary.HasCover {
			coverURL := coversPrefix + summary.CourseID
			courses[position].CoverUrl = &coverURL
		}
	}
	return courses, nil
}

func (server apiServer) ListArchiveRuns(context.Context, gen.ListArchiveRunsRequestObject) (gen.ListArchiveRunsResponseObject, error) {
	latest := server.deps.Archive.Runs()
	runs := make(gen.ListArchiveRuns200JSONResponse, len(latest))
	for position, run := range latest {
		runs[position] = toArchiveRun(run)
	}
	return runs, nil
}

func (server apiServer) PlanCourseArchive(ctx context.Context, request gen.PlanCourseArchiveRequestObject) (gen.PlanCourseArchiveResponseObject, error) {
	plan, err := server.deps.Archive.Plan(ctx, request.CourseId)
	switch {
	case err == nil:
		return gen.PlanCourseArchive200JSONResponse(toArchivePlan(plan)), nil
	case errors.Is(err, archive.ErrCourseNotFound):
		return gen.PlanCourseArchive404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case isUnreadableCatalog(err):
		return gen.PlanCourseArchive422ApplicationProblemPlusJSONResponse{UnreadableCatalogApplicationProblemPlusJSONResponse: unreadableCatalog(err)}, nil
	case isGoogleConflict(err):
		return gen.PlanCourseArchive409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.PlanCourseArchive502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) StartCourseArchive(ctx context.Context, request gen.StartCourseArchiveRequestObject) (gen.StartCourseArchiveResponseObject, error) {
	run, err := server.deps.Archive.Start(ctx, request.CourseId, request.Body.Chapters)
	switch {
	case err == nil:
		return gen.StartCourseArchive202JSONResponse(toArchiveRun(run)), nil
	case errors.Is(err, archive.ErrCourseNotFound):
		return gen.StartCourseArchive404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, archive.ErrNoChapters), errors.Is(err, archive.ErrUnknownChapter):
		return gen.StartCourseArchive400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case isUnreadableCatalog(err):
		return gen.StartCourseArchive422ApplicationProblemPlusJSONResponse{UnreadableCatalogApplicationProblemPlusJSONResponse: unreadableCatalog(err)}, nil
	case isArchiveConflict(err), isGoogleConflict(err):
		return gen.StartCourseArchive409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.StartCourseArchive502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) DownloadCourseArchive(ctx context.Context, request gen.DownloadCourseArchiveRequestObject) (gen.DownloadCourseArchiveResponseObject, error) {
	run, err := server.deps.Archive.StartDownload(ctx, request.CourseId, request.Body.Chapters)
	switch {
	case err == nil:
		return gen.DownloadCourseArchive202JSONResponse(toArchiveRun(run)), nil
	case errors.Is(err, archive.ErrCourseNotFound):
		return gen.DownloadCourseArchive404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, archive.ErrNoChapters), errors.Is(err, archive.ErrUnknownChapter):
		return gen.DownloadCourseArchive400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case isUnreadableCatalog(err):
		return gen.DownloadCourseArchive422ApplicationProblemPlusJSONResponse{UnreadableCatalogApplicationProblemPlusJSONResponse: unreadableCatalog(err)}, nil
	case isArchiveConflict(err), isGoogleConflict(err):
		return gen.DownloadCourseArchive409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.DownloadCourseArchive502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) RemoveArchivedChapters(ctx context.Context, request gen.RemoveArchivedChaptersRequestObject) (gen.RemoveArchivedChaptersResponseObject, error) {
	removal, err := server.deps.Archive.Remove(ctx, request.CourseId, request.Body.Chapters)
	switch {
	case err == nil:
		return gen.RemoveArchivedChapters200JSONResponse{Chapters: removal.Chapters, FreedBytes: removal.FreedBytes}, nil
	case errors.Is(err, archive.ErrCourseNotFound):
		return gen.RemoveArchivedChapters404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, archive.ErrNoChapters), errors.Is(err, archive.ErrUnknownChapter):
		return gen.RemoveArchivedChapters400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case isUnreadableCatalog(err):
		return gen.RemoveArchivedChapters422ApplicationProblemPlusJSONResponse{UnreadableCatalogApplicationProblemPlusJSONResponse: unreadableCatalog(err)}, nil
	case isArchiveConflict(err), isGoogleConflict(err):
		return gen.RemoveArchivedChapters409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.RemoveArchivedChapters502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) RefreshArchive(ctx context.Context, _ gen.RefreshArchiveRequestObject) (gen.RefreshArchiveResponseObject, error) {
	err := server.deps.Archive.Refresh(ctx)
	switch {
	case err == nil:
		return gen.RefreshArchive204Response{}, nil
	case isArchiveConflict(err), isGoogleConflict(err):
		return gen.RefreshArchive409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.RefreshArchive502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) CancelCourseArchive(_ context.Context, request gen.CancelCourseArchiveRequestObject) (gen.CancelCourseArchiveResponseObject, error) {
	err := server.deps.Archive.Cancel(request.CourseId)
	if errors.Is(err, archive.ErrNotQueued) {
		return gen.CancelCourseArchive409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.CancelCourseArchive204Response{}, nil
}

func isUnreadableCatalog(err error) bool {
	return errors.Is(err, archive.ErrUnreadableCatalog) || errors.Is(err, archive.ErrNewerCatalog) || errors.Is(err, archive.ErrSeveralCatalogs)
}

func isArchiveConflict(err error) bool {
	return errors.Is(err, archive.ErrCourseBusy) ||
		errors.Is(err, archive.ErrAlreadyQueued) ||
		errors.Is(err, archive.ErrUnfinishedDownload) ||
		errors.Is(err, archive.ErrIncompleteOnDrive) ||
		errors.Is(err, archive.ErrLocalDiskFull) ||
		errors.Is(err, archive.ErrNotSafeToRemove) ||
		errors.Is(err, archive.ErrAccountChanged) ||
		errors.Is(err, googleaccount.ErrDriveFull)
}

func unreadableCatalog(err error) gen.UnreadableCatalogApplicationProblemPlusJSONResponse {
	return gen.UnreadableCatalogApplicationProblemPlusJSONResponse(problem(http.StatusUnprocessableEntity, err.Error()))
}

func toArchivePlan(plan archive.Plan) gen.ArchivePlan {
	chapters := make([]gen.ArchiveChapter, len(plan.Chapters))
	for position, chapter := range plan.Chapters {
		chapters[position] = gen.ArchiveChapter{
			Dir:          chapter.Dir,
			SizeBytes:    chapter.SizeBytes,
			PendingBytes: chapter.PendingBytes,
			Archived:     chapter.IsArchived,
			Changed:      chapter.HasChanges,
		}
	}
	downloads := make([]gen.ArchiveDownload, len(plan.Downloads))
	for position, chapter := range plan.Downloads {
		downloads[position] = gen.ArchiveDownload{Dir: chapter.Dir, SizeBytes: chapter.SizeBytes, PendingBytes: chapter.PendingBytes, MissingFiles: chapter.MissingFiles}
	}
	return gen.ArchivePlan{
		Chapters:           chapters,
		SharedPendingBytes: plan.SharedPending,
		FreeBytes:          plan.FreeBytes,
		Downloads:          downloads,
		LocalFreeBytes:     plan.LocalFreeBytes,
	}
}

func toArchiveRun(run archive.Run) gen.ArchiveRun {
	converted := gen.ArchiveRun{
		CourseId:         run.CourseID,
		Direction:        gen.ArchiveRunDirection(run.Direction),
		FinishedChapters: run.FinishedChapters,
		State:            gen.ArchiveRunState(run.State),
		TotalFiles:       run.TotalFiles,
		SentFiles:        run.SentFiles,
		SkippedFiles:     run.SkippedFiles,
		TotalBytes:       run.TotalBytes,
		SentBytes:        run.SentBytes,
	}
	if run.CurrentFile != "" {
		converted.CurrentFile = &run.CurrentFile
	}
	if run.Failure != "" {
		converted.Failure = &run.Failure
	}
	return converted
}
