// Package download writes a planned course to disk the way the Python downloader does, so both produce the same tree.
package download

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/platform/pyjson"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

const (
	dirMode            = 0o750
	aria2ControlSuffix = ".aria2"
)

var errUnsafeName = errors.New("name is not a single path element")

type FileFetcher interface {
	FetchFile(ctx context.Context, url, dir, name string) error
}

type HLSFetcher interface {
	FetchHLS(ctx context.Context, playlistURL, outputTemplate string) error
}

type QuizFetcher interface {
	QuizAssessments(ctx context.Context, quizID int64) ([]pyjson.Value, error)
}

type Tools struct {
	Files     FileFetcher
	Streams   HLSFetcher
	Playlists udemy.PlaylistFetcher
	Quizzes   QuizFetcher
}

type Options struct {
	OutputDir string
	// TempDir holds the HLS playlists yt-dlp reads; the caller removes it.
	TempDir  string
	Chapters ChapterFilter
	// CoverURL is the course's cover image; empty skips it.
	CoverURL string
}

type Summary struct {
	Downloaded     int
	AlreadyPresent int
	Failed         []string
}

type courseDownload struct {
	tools   Tools
	options Options
	logger  *slog.Logger
	onEvent func(jobs.Event)
	summary Summary
	causes  []error
}

// Course downloads every selected lecture of the plan; a lecture that fails is recorded and the next one starts.
func Course(ctx context.Context, plan udemy.Plan, tools Tools, options Options, logger *slog.Logger, onEvent func(jobs.Event)) (Summary, error) {
	courseDir, err := makeDir(options.OutputDir, plan.CourseDir)
	if err != nil {
		return Summary{}, err
	}
	if err := writeManifest(courseDir, plan); err != nil {
		return Summary{}, err
	}
	run := &courseDownload{tools: tools, options: options, logger: logger, onEvent: onEvent}
	if err := run.cover(ctx, courseDir); err != nil {
		return Summary{}, err
	}
	planned, pendingSeconds := options.Chapters.schedule(courseDir, plan)
	onEvent(jobs.Event{Kind: jobs.EventCourseStarted, CourseTitle: cmp.Or(plan.CourseTitle, plan.CourseName), TotalLectures: options.Chapters.lectureCount(plan), PendingSeconds: pendingSeconds, Plan: planned})
	for _, chapter := range plan.Chapters {
		if !options.Chapters.includes(chapter.Index) {
			continue
		}
		chapterDir, err := makeDir(courseDir, chapter.Dir)
		if err != nil {
			return run.summary, err
		}
		for _, lecture := range chapter.Lectures {
			if !isSupported(lecture) {
				continue
			}
			if err := run.lecture(ctx, chapter, chapterDir, lecture); err != nil {
				return run.summary, err
			}
		}
		onEvent(jobs.Event{Kind: jobs.EventChapterDone, ChapterIndex: chapter.Index, ChapterDir: chapter.Dir})
	}
	onEvent(jobs.Event{Kind: jobs.EventSummary})
	return run.summary, nil
}

func (run *courseDownload) lecture(ctx context.Context, chapter udemy.ChapterPlan, chapterDir string, lecture udemy.LecturePlan) error {
	at := jobs.Event{ChapterIndex: chapter.Index, ChapterDir: chapter.Dir, LectureNumber: lecture.Number, LectureTitle: lecture.Title, FetchSeconds: videoSecondsToFetch(chapterDir, lecture), WasComplete: isLectureComplete(chapterDir, lecture)}
	run.onEvent(withKind(at, jobs.EventLectureStarted))
	failedBefore := len(run.summary.Failed)
	steps := []func(context.Context, string, udemy.LecturePlan) error{run.mainFile, run.captions, run.assets, run.thumbnails}
	for _, step := range steps {
		if err := step(ctx, chapterDir, lecture); err != nil {
			return run.abort(ctx, at, err)
		}
	}
	if len(run.summary.Failed) > failedBefore {
		failed := withKind(at, jobs.EventLectureFailed)
		failed.Failures = run.summary.Failed[failedBefore:]
		failed.Reason, failed.IsRetryable = describeCauses(run.causes[failedBefore:])
		run.onEvent(failed)
		return nil
	}
	run.onEvent(withKind(at, jobs.EventLectureDone))
	return nil
}

// abort ends the course like an exception in the Python downloader; a cancel ends it without a report.
func (run *courseDownload) abort(ctx context.Context, at jobs.Event, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	failed := withKind(at, jobs.EventLectureFailed)
	failed.Failures = []string{fmt.Sprintf("%s (%v)", at.LectureTitle, err)}
	failed.Reason, failed.IsRetryable = describeCauses([]error{err})
	run.onEvent(failed)
	return fmt.Errorf("download %s: %w", at.LectureTitle, err)
}

func withKind(event jobs.Event, kind jobs.EventKind) jobs.Event {
	event.Kind = kind
	return event
}

func (run *courseDownload) recordFailure(ctx context.Context, failure string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	run.logger.Warn("download failed", "item", failure, "err", err)
	run.summary.Failed = append(run.summary.Failed, failure)
	run.causes = append(run.causes, err)
	return nil
}

// Practices and role plays have no page writer yet.
func isSupported(lecture udemy.LecturePlan) bool {
	return lecture.Kind != udemy.KindQuiz || lecture.Quiz != nil
}

func makeDir(parent, name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return "", fmt.Errorf("%w: %q", errUnsafeName, name)
	}
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}
	return dir, nil
}

// isDownloaded rejects a file aria2c left partial: it keeps a control file next to it until the download completes.
func isDownloaded(path string) bool {
	_, err := os.Stat(path + aria2ControlSuffix)
	return isFile(path) && errors.Is(err, fs.ErrNotExist)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

var permanentFailures = []error{errDRMUnsupported, errNoMedia, errNoVideoSource}

// describeCauses names what went wrong in a lecture; trying again can only help when none of it is permanent.
func describeCauses(causes []error) (string, bool) {
	messages := make([]string, len(causes))
	isRetryable := true
	for position, cause := range causes {
		messages[position] = cause.Error()
		if slices.ContainsFunc(permanentFailures, func(permanent error) bool { return errors.Is(cause, permanent) }) {
			isRetryable = false
		}
	}
	return strings.Join(messages, "; "), isRetryable
}
