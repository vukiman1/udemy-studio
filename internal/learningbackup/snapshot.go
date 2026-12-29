package learningbackup

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

const currentSchema = 1

var (
	ErrUnreadableBackup = errors.New("the backup cannot be read")
	ErrNewerBackup      = errors.New("the backup was made by a newer version of the app")
	errUndated          = errors.New("a date is missing")
)

type Snapshot struct {
	Progress []progress.Record
	Notes    []notes.Note
}

func (snapshot Snapshot) IsEmpty() bool {
	return len(snapshot.Progress) == 0 && len(snapshot.Notes) == 0
}

type document struct {
	Schema   int             `json:"schema"`
	Progress []savedProgress `json:"progress"`
	Notes    []savedNote     `json:"notes"`
}

type savedProgress struct {
	Key             string     `json:"key"`
	PositionSeconds float64    `json:"positionSeconds"`
	DurationSeconds float64    `json:"durationSeconds"`
	CompletedAt     *time.Time `json:"completedAt,omitempty"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

type savedNote struct {
	Key       string    `json:"key"`
	AtSeconds float64   `json:"atSeconds"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func Encode(snapshot Snapshot) ([]byte, error) {
	content := document{
		Schema:   currentSchema,
		Progress: make([]savedProgress, 0, len(snapshot.Progress)),
		Notes:    make([]savedNote, 0, len(snapshot.Notes)),
	}
	for _, record := range snapshot.Progress {
		content.Progress = append(content.Progress, savedProgress{
			Key:             record.LectureKey,
			PositionSeconds: record.PositionSeconds,
			DurationSeconds: record.DurationSeconds,
			CompletedAt:     record.CompletedAt,
			UpdatedAt:       record.UpdatedAt,
		})
	}
	for _, note := range snapshot.Notes {
		content.Notes = append(content.Notes, savedNote{
			Key:       note.LectureKey,
			AtSeconds: note.AtSeconds,
			Body:      note.Body,
			CreatedAt: note.CreatedAt,
			UpdatedAt: note.UpdatedAt,
		})
	}
	slices.SortFunc(content.Progress, func(a, b savedProgress) int { return cmp.Compare(a.Key, b.Key) })
	slices.SortFunc(content.Notes, func(a, b savedNote) int {
		return cmp.Or(cmp.Compare(a.Key, b.Key), a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Body, b.Body))
	})
	raw, err := json.Marshal(content)
	if err != nil {
		return nil, fmt.Errorf("encode the backup: %w", err)
	}
	return raw, nil
}

func Decode(raw []byte) (Snapshot, error) {
	var version struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return Snapshot{}, unreadable(err)
	}
	if version.Schema > currentSchema {
		return Snapshot{}, ErrNewerBackup
	}
	if version.Schema != currentSchema {
		return Snapshot{}, fmt.Errorf("%w: unknown schema %d", ErrUnreadableBackup, version.Schema)
	}
	var content document
	if err := json.Unmarshal(raw, &content); err != nil {
		return Snapshot{}, unreadable(err)
	}
	var snapshot Snapshot
	for _, saved := range content.Progress {
		record, err := saved.record()
		if err != nil {
			return Snapshot{}, unreadable(err)
		}
		snapshot.Progress = append(snapshot.Progress, record)
	}
	for _, saved := range content.Notes {
		note, err := saved.note()
		if err != nil {
			return Snapshot{}, unreadable(err)
		}
		snapshot.Notes = append(snapshot.Notes, note)
	}
	return snapshot, nil
}

func (saved savedProgress) record() (progress.Record, error) {
	record := progress.Record{
		LectureKey:      saved.Key,
		PositionSeconds: saved.PositionSeconds,
		DurationSeconds: saved.DurationSeconds,
		CompletedAt:     saved.CompletedAt,
		UpdatedAt:       saved.UpdatedAt,
	}
	if saved.UpdatedAt.IsZero() {
		return progress.Record{}, fmt.Errorf("progress of %q: %w", saved.Key, errUndated)
	}
	return record, record.Validate()
}

func (saved savedNote) note() (notes.Note, error) {
	note := notes.Note{
		LectureKey: saved.Key,
		AtSeconds:  saved.AtSeconds,
		Body:       saved.Body,
		CreatedAt:  saved.CreatedAt,
		UpdatedAt:  saved.UpdatedAt,
	}
	if saved.CreatedAt.IsZero() || saved.UpdatedAt.IsZero() {
		return notes.Note{}, fmt.Errorf("note of %q: %w", saved.Key, errUndated)
	}
	return note, note.Validate()
}

func unreadable(err error) error { return fmt.Errorf("%w: %w", ErrUnreadableBackup, err) }
