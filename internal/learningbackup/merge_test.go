package learningbackup_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

func withID(note notes.Note, id int64) notes.Note {
	note.ID = id
	return note
}

func TestMergeNeverMovesProgressBack(t *testing.T) {
	earlier, later := studiedAt, studiedAt.Add(time.Hour)
	cases := map[string]struct {
		local, incoming progress.Record
		want            []progress.Record
	}{
		"the machine is newer":     {watched("a", 90, later), watched("a", 10, earlier), nil},
		"the backup is newer":      {watched("a", 10, earlier), watched("a", 90, later), []progress.Record{watched("a", 90, later)}},
		"both saved at once":       {watched("a", 10, earlier), watched("a", 90, earlier), nil},
		"completed on the machine": {completed(watched("a", 119, earlier), earlier), watched("a", 5, later), []progress.Record{completed(watched("a", 5, later), earlier)}},
		"completed in the backup":  {watched("a", 5, later), completed(watched("a", 119, earlier), earlier), []progress.Record{completed(watched("a", 5, later), earlier)}},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			changes := learningbackup.Merge(
				learningbackup.Snapshot{Progress: []progress.Record{testCase.local}},
				learningbackup.Snapshot{Progress: []progress.Record{testCase.incoming}},
				nil,
			)
			if diff := cmp.Diff(learningbackup.Changes{Progress: testCase.want}, changes); diff != "" {
				t.Errorf("changes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMergeKeepsTheLatestEditOfANote(t *testing.T) {
	later := studiedAt.Add(time.Hour)
	local := learningbackup.Snapshot{Notes: []notes.Note{
		withID(written("a", "edited here", studiedAt, later), 7),
		withID(written("b", "old here", studiedAt, studiedAt), 8),
	}}
	incoming := learningbackup.Snapshot{Notes: []notes.Note{
		written("a", "old there", studiedAt, studiedAt),
		written("b", "edited there", studiedAt, later),
		written("b", "only there", later, later),
	}}
	want := learningbackup.Changes{
		NewNotes:    []notes.Note{written("b", "only there", later, later)},
		EditedNotes: []notes.Note{withID(written("b", "edited there", studiedAt, later), 8)},
	}
	if diff := cmp.Diff(want, learningbackup.Merge(local, incoming, nil)); diff != "" {
		t.Errorf("changes mismatch (-want +got):\n%s", diff)
	}
}

func TestMergeFollowsLecturesToTheirUdemyKeys(t *testing.T) {
	later := studiedAt.Add(time.Hour)
	renames := map[string]string{"c/01/001 A": "udemy-lecture:1"}
	local := learningbackup.Snapshot{Notes: []notes.Note{withID(written("udemy-lecture:1", "SYN", studiedAt, studiedAt), 3)}}
	incoming := learningbackup.Snapshot{
		Progress: []progress.Record{watched("c/01/001 A", 10, studiedAt), watched("udemy-lecture:1", 60, later)},
		Notes:    []notes.Note{written("c/01/001 A", "SYN", studiedAt, studiedAt)},
	}
	want := learningbackup.Changes{Progress: []progress.Record{watched("udemy-lecture:1", 60, later)}}
	if diff := cmp.Diff(want, learningbackup.Merge(local, incoming, renames)); diff != "" {
		t.Errorf("changes mismatch (-want +got):\n%s", diff)
	}
	slices.Reverse(incoming.Progress)
	if diff := cmp.Diff(want, learningbackup.Merge(local, incoming, renames)); diff != "" {
		t.Errorf("changes depend on the order of the backup (-want +got):\n%s", diff)
	}
}

func TestMergeMatchesLecturesNotYetMovedToTheirUdemyKeys(t *testing.T) {
	later := studiedAt.Add(time.Hour)
	renames := map[string]string{"c/01/001 A": "udemy-lecture:1"}
	local := learningbackup.Snapshot{
		Progress: []progress.Record{completed(watched("c/01/001 A", 119, later), later)},
		Notes:    []notes.Note{withID(written("c/01/001 A", "SYN", studiedAt, studiedAt), 3)},
	}
	incoming := learningbackup.Snapshot{
		Progress: []progress.Record{watched("udemy-lecture:1", 10, studiedAt)},
		Notes:    []notes.Note{written("udemy-lecture:1", "SYN", studiedAt, studiedAt)},
	}
	if diff := cmp.Diff(learningbackup.Changes{}, learningbackup.Merge(local, incoming, renames)); diff != "" {
		t.Errorf("an older backup changed the machine (-want +got):\n%s", diff)
	}
}
