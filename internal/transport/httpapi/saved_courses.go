package httpapi

import (
	"context"
	"errors"

	"github.com/vukiman1/udemy-studio/internal/download"
	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/savedcourse"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

func (server apiServer) ListSavedCourses(ctx context.Context, _ gen.ListSavedCoursesRequestObject) (gen.ListSavedCoursesResponseObject, error) {
	if server.deps.SavedCourses == nil {
		return gen.ListSavedCourses503ApplicationProblemPlusJSONResponse{DownloadsUnavailableApplicationProblemPlusJSONResponse: downloadsUnavailable()}, nil
	}
	courses, err := server.deps.SavedCourses.List(ctx)
	if err != nil {
		return nil, err
	}
	response := make(gen.ListSavedCourses200JSONResponse, len(courses))
	for position, course := range courses {
		response[position] = toSavedCourse(course)
	}
	return response, nil
}

func (server apiServer) AddSavedCourse(ctx context.Context, request gen.AddSavedCourseRequestObject) (gen.AddSavedCourseResponseObject, error) {
	if server.deps.SavedCourses == nil {
		return gen.AddSavedCourse503ApplicationProblemPlusJSONResponse{DownloadsUnavailableApplicationProblemPlusJSONResponse: downloadsUnavailable()}, nil
	}
	course, err := server.deps.SavedCourses.Add(ctx, request.Body.CourseUrl)
	switch {
	case err == nil:
		return gen.AddSavedCourse201JSONResponse(toSavedCourse(course)), nil
	case errors.Is(err, udemy.ErrInvalidCourseURL):
		return gen.AddSavedCourse400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case errors.Is(err, savedcourse.ErrDuplicate):
		return gen.AddSavedCourse409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) ChangeSavedCourseUrl(ctx context.Context, request gen.ChangeSavedCourseUrlRequestObject) (gen.ChangeSavedCourseUrlResponseObject, error) {
	if server.deps.SavedCourses == nil {
		return gen.ChangeSavedCourseUrl503ApplicationProblemPlusJSONResponse{DownloadsUnavailableApplicationProblemPlusJSONResponse: downloadsUnavailable()}, nil
	}
	course, err := server.deps.SavedCourses.ChangeURL(ctx, request.Id, request.Body.CourseUrl)
	switch {
	case err == nil:
		return gen.ChangeSavedCourseUrl200JSONResponse(toSavedCourse(course)), nil
	case errors.Is(err, udemy.ErrInvalidCourseURL):
		return gen.ChangeSavedCourseUrl400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case errors.Is(err, savedcourse.ErrNotFound):
		return gen.ChangeSavedCourseUrl404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	case errors.Is(err, savedcourse.ErrDuplicate):
		return gen.ChangeSavedCourseUrl409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) DeleteSavedCourse(ctx context.Context, request gen.DeleteSavedCourseRequestObject) (gen.DeleteSavedCourseResponseObject, error) {
	if server.deps.SavedCourses == nil {
		return gen.DeleteSavedCourse503ApplicationProblemPlusJSONResponse{DownloadsUnavailableApplicationProblemPlusJSONResponse: downloadsUnavailable()}, nil
	}
	err := server.deps.SavedCourses.Delete(ctx, request.Id)
	switch {
	case err == nil:
		return gen.DeleteSavedCourse204Response{}, nil
	case errors.Is(err, savedcourse.ErrNotFound):
		return gen.DeleteSavedCourse404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	default:
		return nil, err
	}
}

func (server apiServer) PreviewSavedCourse(ctx context.Context, request gen.PreviewSavedCourseRequestObject) (gen.PreviewSavedCourseResponseObject, error) {
	if server.deps.SavedCourses == nil || server.deps.Previewer == nil {
		return gen.PreviewSavedCourse503ApplicationProblemPlusJSONResponse{DownloadsUnavailableApplicationProblemPlusJSONResponse: downloadsUnavailable()}, nil
	}
	course, err := server.deps.SavedCourses.Get(ctx, request.Id)
	if errors.Is(err, savedcourse.ErrNotFound) {
		return gen.PreviewSavedCourse404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	}
	if err != nil {
		return nil, err
	}
	preview, err := server.deps.Previewer.Preview(ctx, course.CourseURL)
	if err != nil {
		return previewFailure(err)
	}
	if err := server.deps.SavedCourses.RememberTitle(ctx, course.ID, preview.CourseTitle); err != nil {
		return nil, err
	}
	return gen.PreviewSavedCourse200JSONResponse(toCoursePreview(preview)), nil
}

func previewFailure(err error) (gen.PreviewSavedCourseResponseObject, error) {
	var previewError *download.PreviewError
	if !errors.As(err, &previewError) {
		return nil, err
	}
	switch previewError.Kind {
	case jobs.ErrorKindLogin, jobs.ErrorKindChromeAccess:
		return gen.PreviewSavedCourse400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badRequest(err)}, nil
	case jobs.ErrorKindCourseNotFound:
		return gen.PreviewSavedCourse404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound(err.Error())}, nil
	default:
		return gen.PreviewSavedCourse502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	}
}

func toSavedCourse(course savedcourse.Course) gen.SavedCourse {
	saved := gen.SavedCourse{Id: course.ID, CourseUrl: course.CourseURL, CreatedAt: course.CreatedAt}
	if course.Title != "" {
		saved.Title = &course.Title
	}
	return saved
}

func toCoursePreview(preview download.Preview) gen.CoursePreview {
	response := gen.CoursePreview{Title: preview.CourseTitle, Chapters: make([]gen.ChapterPreview, len(preview.Chapters)), Warnings: preview.Warnings}
	if response.Warnings == nil {
		response.Warnings = []string{}
	}
	for position, chapter := range preview.Chapters {
		lectures := make([]gen.LecturePreview, len(chapter.Lectures))
		for lecturePosition, lecture := range chapter.Lectures {
			lectures[lecturePosition] = gen.LecturePreview{
				Number:            lecture.Number,
				Title:             lecture.Title,
				Kind:              string(lecture.Kind),
				IsMainFilePresent: lecture.IsMainFilePresent,
				IsPresent:         lecture.IsPresent,
				IsDownloadable:    lecture.IsDownloadable,
			}
			if lecture.DurationSeconds > 0 {
				lectures[lecturePosition].DurationSeconds = &lecture.DurationSeconds
			}
		}
		response.Chapters[position] = gen.ChapterPreview{Index: chapter.Index, Dir: chapter.Dir, Lectures: lectures}
	}
	return response
}
