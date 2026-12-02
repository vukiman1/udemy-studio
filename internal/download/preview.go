package download

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vukiman1/udemy-studio/internal/jobs"
	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

type LecturePreview struct {
	Number          int
	Title           string
	Kind            udemy.LectureKind
	DurationSeconds int
	// IsMainFilePresent is true when only captions or the seek bar preview are left to fetch.
	IsMainFilePresent bool
	IsPresent         bool
	IsDownloadable    bool
}

type ChapterPreview struct {
	Index    int
	Dir      string
	Lectures []LecturePreview
}

// Preview is what a download of the course would do, without downloading anything.
type Preview struct {
	CourseTitle string
	Chapters    []ChapterPreview
	Warnings    []string
}

// PreviewError says why a course could not be previewed, in the terms a failed download job uses.
type PreviewError struct {
	Kind jobs.ErrorKind
	Err  error
}

func (previewError *PreviewError) Error() string {
	return fmt.Sprintf("preview the course: %v", previewError.Err)
}

func (previewError *PreviewError) Unwrap() error { return previewError.Err }

func NewPreview(outputDir string, plan udemy.Plan) Preview {
	preview := Preview{CourseTitle: plan.CourseTitle, Chapters: make([]ChapterPreview, len(plan.Chapters)), Warnings: plan.Warnings}
	for position, chapter := range plan.Chapters {
		chapterPreview := ChapterPreview{Index: chapter.Index, Dir: chapter.Dir, Lectures: make([]LecturePreview, len(chapter.Lectures))}
		for lecturePosition, lecture := range chapter.Lectures {
			chapterPreview.Lectures[lecturePosition] = LecturePreview{
				Number:            lecture.Number,
				Title:             lecture.Title,
				Kind:              lecture.Kind,
				DurationSeconds:   lecture.DurationSeconds,
				IsMainFilePresent: isDownloaded(filepath.Join(filepath.Join(outputDir, plan.CourseDir, chapter.Dir), lecture.File)),
				IsPresent:         isLectureComplete(filepath.Join(outputDir, plan.CourseDir, chapter.Dir), lecture),
				IsDownloadable:    isDownloadable(lecture),
			}
		}
		preview.Chapters[position] = chapterPreview
	}
	return preview
}

// isDownloadable is false for what a download skips or can only record as failed, which would otherwise look new forever.
func isDownloadable(lecture udemy.LecturePlan) bool {
	switch lecture.Kind {
	case udemy.KindVideo:
		return true
	case udemy.KindHTML:
		return lecture.HTMLBody != "" || slices.ContainsFunc(lecture.Assets, func(asset udemy.AssetPlan) bool { return asset.Type == udemy.AssetArticle })
	case udemy.KindQuiz:
		return isSupported(lecture)
	default:
		return false
	}
}

// A lecture is complete only when its captions and seek bar preview are there too, so an older download is offered the new files.
func isLectureComplete(chapterDir string, lecture udemy.LecturePlan) bool {
	if !isDownloaded(filepath.Join(chapterDir, lecture.File)) {
		return false
	}
	for _, caption := range lecture.Captions {
		finalFile := caption.File
		if strings.HasSuffix(caption.File, vttExtension) {
			finalFile = caption.SRTFile
		}
		if !isDownloaded(filepath.Join(chapterDir, finalFile)) {
			return false
		}
	}
	if lecture.Thumbnails == nil {
		return true
	}
	vttName, spriteName := library.ThumbnailNames(lecture.ID)
	thumbnailsDir := filepath.Join(chapterDir, library.ThumbnailsDir)
	return isDownloaded(filepath.Join(thumbnailsDir, vttName)) && isDownloaded(filepath.Join(thumbnailsDir, spriteName))
}
