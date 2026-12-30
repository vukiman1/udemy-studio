package sqlite

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/vukiman1/udemy-studio/internal/transcode"
)

func TestQueuedCompressionsKeepTheirOrderUntilRemoved(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionQueueStore(database)
	for _, queued := range []transcode.QueuedCourse{
		{CourseID: "sql", Chapters: []string{"01 - Intro"}},
		{CourseID: "go", Chapters: []string{"02 - \"Types\""}},
		{CourseID: "aws", Chapters: []string{"03 - S3"}},
		{CourseID: "sql", Chapters: []string{"01 - Intro", "02 - Joins"}},
	} {
		if err := store.Save(t.Context(), queued); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	if err := store.Remove(t.Context(), "go"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	want := []transcode.QueuedCourse{{CourseID: "sql", Chapters: []string{"01 - Intro", "02 - Joins"}}, {CourseID: "aws", Chapters: []string{"03 - S3"}}}
	if queue, err := store.List(t.Context()); err != nil || !reflect.DeepEqual(queue, want) {
		t.Errorf("List = %+v, %v; want %+v", queue, err, want)
	}
}
