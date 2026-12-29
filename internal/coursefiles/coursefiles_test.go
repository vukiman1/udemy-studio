package coursefiles

import (
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
)

func TestUnfinishedAndHiddenFilesAreLeftOut(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"go/.course.json":                 {Data: []byte("{}")},
		"go/cover.jpg":                    {Data: []byte("cover")},
		"go/.DS_Store":                    {Data: []byte("finder")},
		"go/01 Intro/001 A.mp4":           {Data: []byte("video")},
		"go/01 Intro/002 B.mp4.part":      {Data: []byte("half")},
		"go/01 Intro/thumbnails/1.jpg":    {Data: []byte("frame")},
		"go/.tmp/003 C.mp4":               {Data: []byte("hidden")},
		"rust/01 Intro/001 Elsewhere.mp4": {Data: []byte("other course")},
	}
	listed, err := List(files, "go")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	paths := make([]string, len(listed))
	for position, file := range listed {
		paths[position] = file.Path
	}
	want := []string{".course.json", "01 Intro/001 A.mp4", "01 Intro/thumbnails/1.jpg", "cover.jpg"}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Errorf("listed files (-want +got):\n%s", diff)
	}
}
