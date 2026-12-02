package download

import (
	"io/fs"
	"os"
	"slices"
	"testing"

	"github.com/vukiman1/udemy-studio/internal/library"
	"github.com/vukiman1/udemy-studio/internal/udemy"
)

const (
	spriteURL    = "https://cdn.example/thumb-sprites.jpg?sig=1"
	spriteVTTURL = "https://cdn.example/thumb-sprites.vtt?sig=1"
)

func planWithPreview(vttURL string) udemy.Plan {
	plan := samplePlan()
	plan.Chapters[0].Lectures[0].Thumbnails = &udemy.ThumbnailSprite{ImageURL: spriteURL, VTTURL: vttURL}
	return plan
}

func TestLibraryFindsTheSeekPreviewOfADownloadedVideo(t *testing.T) {
	outputDir := t.TempDir()
	if _, _, err := runCourse(t, t.Context(), planWithPreview(spriteVTTURL), &fakeTools{}, outputDir); err != nil {
		t.Fatalf("Course: %v", err)
	}
	scanned, err := library.Scan(os.DirFS(outputDir))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	welcome := scanned.Courses[0].Chapters[0].Lectures[0]
	if welcome.Thumbnails == nil || len(welcome.Attachments) != 2 {
		t.Fatalf("thumbnails = %v, attachments = %v", welcome.Thumbnails, welcome.Attachments)
	}
	vtt, err := fs.ReadFile(os.DirFS(outputDir), welcome.Thumbnails.VTTPath)
	if err != nil {
		t.Fatalf("read VTT: %v", err)
	}
	want := "WEBVTT\n\n00:00:00.000 --> 00:00:05.000\n101.jpg#xywh=0,0,160,90\n"
	if string(vtt) != want {
		t.Errorf("VTT = %q, want %q", vtt, want)
	}

	rerun := &fakeTools{}
	if _, _, err := runCourse(t, t.Context(), planWithPreview(spriteVTTURL), rerun, outputDir); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if slices.Contains(rerun.fetched, "101.jpg") {
		t.Errorf("rerun fetched %v, want the preview kept", rerun.fetched)
	}
}

func TestSeekPreviewThatCannotBeFetchedCostsOnlyThePreview(t *testing.T) {
	for name, vttURL := range map[string]string{"download fails": failingURL, "no sprite tiles": "https://cdn.example/other.vtt"} {
		t.Run(name, func(t *testing.T) {
			outputDir := t.TempDir()
			summary, _, err := runCourse(t, t.Context(), planWithPreview(vttURL), &fakeTools{}, outputDir)
			if err != nil {
				t.Fatalf("Course: %v", err)
			}
			scanned, err := library.Scan(os.DirFS(outputDir))
			if err != nil {
				t.Fatalf("Scan: %v", err)
			}
			if preview := scanned.Courses[0].Chapters[0].Lectures[0].Thumbnails; preview != nil || !slices.Equal(summary.Failed, []string{"004 Locked"}) {
				t.Errorf("thumbnails = %v, failed = %v", preview, summary.Failed)
			}
		})
	}
}
