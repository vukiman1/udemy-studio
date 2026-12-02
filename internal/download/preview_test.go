package download

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

func TestPreviewMarksWhatIsAlreadyOnDiskAndWhatCannotBeDownloaded(t *testing.T) {
	outputDir := t.TempDir()
	chapterDir := filepath.Join(outputDir, "course", "01 - Intro")
	if err := os.MkdirAll(chapterDir, dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chapterDir, "001 Welcome.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chapterDir, "002 Partial.mp4"+aria2ControlSuffix), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	plan := udemy.Plan{CourseTitle: "Go", CourseDir: "course", Chapters: []udemy.ChapterPlan{{Index: 1, Dir: "01 - Intro", Lectures: []udemy.LecturePlan{
		{Number: 1, Title: "Welcome", Kind: udemy.KindVideo, File: "001 Welcome.mp4"},
		{Number: 2, Title: "Partial", Kind: udemy.KindVideo, File: "002 Partial.mp4"},
		{Number: 3, Title: "Practice", Kind: udemy.KindQuiz, File: "003 Practice.html"},
	}}}}

	lectures := NewPreview(outputDir, plan).Chapters[0].Lectures

	want := []struct{ isPresent, isDownloadable bool }{{true, true}, {false, true}, {false, false}}
	for position, expected := range want {
		if lectures[position].IsPresent != expected.isPresent || lectures[position].IsDownloadable != expected.isDownloadable {
			t.Errorf("lecture %d = %+v; want present %v, supported %v", position+1, lectures[position], expected.isPresent, expected.isDownloadable)
		}
	}
}

func TestAnOlderDownloadIsOfferedTheSeekBarPreviewItLacks(t *testing.T) {
	outputDir := t.TempDir()
	chapterDir := filepath.Join(outputDir, "course", "01 - Intro")
	if err := os.MkdirAll(chapterDir, dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chapterDir, "001 Welcome.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := udemy.Plan{CourseDir: "course", Chapters: []udemy.ChapterPlan{{Index: 1, Dir: "01 - Intro", Lectures: []udemy.LecturePlan{
		{Number: 1, ID: 42, Title: "Welcome", Kind: udemy.KindVideo, File: "001 Welcome.mp4", Thumbnails: &udemy.ThumbnailSprite{ImageURL: "sprite", VTTURL: "vtt"}},
	}}}}
	withoutPreview := NewPreview(outputDir, plan).Chapters[0].Lectures[0]
	if withoutPreview.IsPresent || !withoutPreview.IsMainFilePresent {
		t.Fatalf("lecture = %+v; want incomplete, with its video on disk", withoutPreview)
	}

	thumbnailsDir := filepath.Join(chapterDir, library.ThumbnailsDir)
	if err := os.MkdirAll(thumbnailsDir, dirMode); err != nil {
		t.Fatal(err)
	}
	vttName, spriteName := library.ThumbnailNames(42)
	for _, name := range []string{vttName, spriteName} {
		if err := os.WriteFile(filepath.Join(thumbnailsDir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !NewPreview(outputDir, plan).Chapters[0].Lectures[0].IsPresent {
		t.Error("a lecture with all its files was not reported complete")
	}
}

func TestLecturesADownloadCannotFetchAreNotOfferedAsNew(t *testing.T) {
	plan := udemy.Plan{Chapters: []udemy.ChapterPlan{{Index: 1, Lectures: []udemy.LecturePlan{
		{Number: 1, Kind: udemy.KindDRM},
		{Number: 2, Kind: udemy.KindUnavailable},
		{Number: 3, Kind: udemy.KindHTML},
		{Number: 4, Kind: udemy.KindHTML, HTMLBody: "<p>text</p>"},
	}}}}
	lectures := NewPreview(t.TempDir(), plan).Chapters[0].Lectures
	for position, want := range []bool{false, false, false, true} {
		if lectures[position].IsDownloadable != want {
			t.Errorf("lecture %d IsDownloadable = %v; want %v", position+1, lectures[position].IsDownloadable, want)
		}
	}
}

func TestALectureMissingOnlyItsSeekBarPreviewCostsNoVideoTime(t *testing.T) {
	outputDir := t.TempDir()
	chapterDir := filepath.Join(outputDir, "course", "01 - Intro")
	if err := os.MkdirAll(chapterDir, dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chapterDir, "001 Welcome.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := udemy.Plan{CourseDir: "course", Chapters: []udemy.ChapterPlan{{Index: 1, Dir: "01 - Intro", Lectures: []udemy.LecturePlan{
		{Number: 1, ID: 1, Title: "Welcome", Kind: udemy.KindVideo, File: "001 Welcome.mp4", DurationSeconds: 300, Thumbnails: &udemy.ThumbnailSprite{ImageURL: "sprite", VTTURL: "vtt"}},
		{Number: 2, ID: 2, Title: "Next", Kind: udemy.KindVideo, File: "002 Next.mp4", DurationSeconds: 120},
	}}}}

	planned, pendingSeconds := ChapterFilter(nil).schedule(filepath.Join(outputDir, "course"), plan)

	if pendingSeconds != 120 {
		t.Errorf("pendingSeconds = %d; want only the 120s of the video that is not on disk", pendingSeconds)
	}
	if planned[0].Lectures[0].IsComplete {
		t.Error("the lecture missing its seek bar preview was planned as complete")
	}
}
