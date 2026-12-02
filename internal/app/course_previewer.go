package app

import (
	"context"
	"log/slog"

	"github.com/vukiman1/udemy-studio/internal/download"
	"github.com/vukiman1/udemy-studio/internal/login"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

// coursePreviewer plans a course with the login a download would use, skipping the HLS playlists so nothing but the curriculum is fetched.
type coursePreviewer struct {
	login           *login.Service
	outputDir       string
	captionLanguage string
	logger          *slog.Logger
}

func (previewer coursePreviewer) Preview(ctx context.Context, courseURL string) (download.Preview, error) {
	plan, err := previewer.plan(ctx, courseURL)
	if err != nil {
		return download.Preview{}, &download.PreviewError{Kind: classifyDownloadError(err), Err: err}
	}
	return download.NewPreview(previewer.outputDir, plan), nil
}

func (previewer coursePreviewer) plan(ctx context.Context, courseURL string) (udemy.Plan, error) {
	ref, err := udemy.ParseCourseURL(courseURL)
	if err != nil {
		return udemy.Plan{}, err
	}
	token, err := previewer.login.Token(ctx, ref.Host())
	if err != nil {
		return udemy.Plan{}, err
	}
	client, err := visitedClient(ctx, ref, token, previewer.logger)
	if err != nil {
		return udemy.Plan{}, err
	}
	options := udemy.PlanOptions{Quality: udemy.BestQuality, CaptionLanguage: previewer.captionLanguage, DownloadAssets: true, SkipHLS: true}
	return planCourse(ctx, client, ref, options, previewer.logger)
}
