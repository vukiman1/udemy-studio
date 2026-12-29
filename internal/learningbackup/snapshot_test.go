package learningbackup_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

var studiedAt = time.Date(2026, 12, 29, 7, 20, 0, 123456789, time.UTC)

func watched(key string, position float64, updatedAt time.Time) progress.Record {
	return progress.Record{LectureKey: key, PositionSeconds: position, DurationSeconds: 120, UpdatedAt: updatedAt}
}

func completed(record progress.Record, completedAt time.Time) progress.Record {
	record.CompletedAt = &completedAt
	return record
}

func written(key, body string, createdAt, updatedAt time.Time) notes.Note {
	return notes.Note{LectureKey: key, AtSeconds: 75.9, Body: body, CreatedAt: createdAt, UpdatedAt: updatedAt}
}

func TestEncodingIsStableAndReadsBack(t *testing.T) {
	snapshot := learningbackup.Snapshot{
		Progress: []progress.Record{watched("a", 42.5, studiedAt), completed(watched("b", 119, studiedAt), studiedAt)},
		Notes: []notes.Note{
			written("a", "Bắt tay <ba> bước\nSYN", studiedAt, studiedAt),
			written("a", "ACK", studiedAt.Add(time.Nanosecond), studiedAt.Add(time.Hour)),
		},
	}
	raw, err := learningbackup.Encode(snapshot)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	reordered := learningbackup.Snapshot{Progress: slices.Clone(snapshot.Progress), Notes: slices.Clone(snapshot.Notes)}
	slices.Reverse(reordered.Progress)
	slices.Reverse(reordered.Notes)
	again, err := learningbackup.Encode(reordered)
	if err != nil {
		t.Fatalf("Encode reordered: %v", err)
	}
	if string(raw) != string(again) {
		t.Errorf("the same data encodes differently:\n%s\n%s", raw, again)
	}
	decoded, err := learningbackup.Decode(raw)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if diff := cmp.Diff(snapshot, decoded); diff != "" {
		t.Errorf("decoded snapshot mismatch (-want +got):\n%s", diff)
	}
}

func TestABrokenBackupIsRefusedAsAWhole(t *testing.T) {
	const goodProgress = `{"key":"a","positionSeconds":1,"durationSeconds":10,"updatedAt":"2026-12-29T07:20:00Z"}`
	cases := map[string]struct {
		raw  string
		want error
	}{
		"not json":            {`<html>`, learningbackup.ErrUnreadableBackup},
		"no schema":           {`{"progress":[` + goodProgress + `]}`, learningbackup.ErrUnreadableBackup},
		"a zero duration":     {`{"schema":1,"progress":[` + goodProgress + `,{"key":"b","positionSeconds":0,"durationSeconds":0,"updatedAt":"2026-12-29T07:20:00Z"}]}`, learningbackup.ErrUnreadableBackup},
		"progress undated":    {`{"schema":1,"progress":[{"key":"b","positionSeconds":0,"durationSeconds":9}]}`, learningbackup.ErrUnreadableBackup},
		"an empty note":       {`{"schema":1,"progress":[` + goodProgress + `],"notes":[{"key":"a","atSeconds":1,"body":" ","createdAt":"2026-12-29T07:20:00Z","updatedAt":"2026-12-29T07:20:00Z"}]}`, learningbackup.ErrUnreadableBackup},
		"a note without date": {`{"schema":1,"notes":[{"key":"a","atSeconds":1,"body":"SYN"}]}`, learningbackup.ErrUnreadableBackup},
		"a newer schema":      {`{"schema":2,"progress":"in another shape"}`, learningbackup.ErrNewerBackup},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			snapshot, err := learningbackup.Decode([]byte(testCase.raw))
			if !errors.Is(err, testCase.want) || !snapshot.IsEmpty() {
				t.Errorf("Decode = %+v, %v; want nothing and %v", snapshot, err, testCase.want)
			}
		})
	}
}
