package learningbackup

import (
	"maps"
	"slices"

	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

type Changes struct {
	Progress    []progress.Record
	NewNotes    []notes.Note
	EditedNotes []notes.Note
}

type noteIdentity struct {
	lectureKey string
	createdAt  int64
}

func Merge(local, incoming Snapshot, keyRenames map[string]string) Changes {
	changes := Changes{Progress: mergeProgress(local.Progress, incoming.Progress, keyRenames)}
	changes.NewNotes, changes.EditedNotes = mergeNotes(local.Notes, incoming.Notes, keyRenames)
	return changes
}

func mergeProgress(local, incoming []progress.Record, keyRenames map[string]string) []progress.Record {
	current := make(map[string]progress.Record, len(local))
	for _, record := range local {
		record.LectureKey = renamed(record.LectureKey, keyRenames)
		if known, found := current[record.LectureKey]; found {
			record, _ = combine(known, record)
		}
		current[record.LectureKey] = record
	}
	changed := map[string]progress.Record{}
	for _, record := range incoming {
		record.LectureKey = renamed(record.LectureKey, keyRenames)
		known, found := current[record.LectureKey]
		merged, isChanged := record, true
		if found {
			merged, isChanged = combine(known, record)
		}
		if isChanged {
			current[record.LectureKey], changed[record.LectureKey] = merged, merged
		}
	}
	var records []progress.Record
	for _, key := range slices.Sorted(maps.Keys(changed)) {
		records = append(records, changed[key])
	}
	return records
}

func combine(known, incoming progress.Record) (progress.Record, bool) {
	isNewer := incoming.UpdatedAt.After(known.UpdatedAt)
	isNewlyCompleted := !known.IsCompleted() && incoming.IsCompleted()
	merged := known
	if isNewer {
		merged = incoming
	}
	merged.CompletedAt = known.CompletedAt
	if isNewlyCompleted {
		merged.CompletedAt = incoming.CompletedAt
	}
	return merged, isNewer || isNewlyCompleted
}

func mergeNotes(local, incoming []notes.Note, keyRenames map[string]string) (added, edited []notes.Note) {
	current := make(map[noteIdentity]notes.Note, len(local))
	for _, note := range local {
		note.LectureKey = renamed(note.LectureKey, keyRenames)
		current[identify(note)] = note
	}
	isChanged := map[noteIdentity]bool{}
	var changed []noteIdentity
	for _, note := range incoming {
		note.LectureKey = renamed(note.LectureKey, keyRenames)
		identity := identify(note)
		known, found := current[identity]
		if found && !note.UpdatedAt.After(known.UpdatedAt) {
			continue
		}
		note.ID = known.ID
		current[identity] = note
		if !isChanged[identity] {
			isChanged[identity] = true
			changed = append(changed, identity)
		}
	}
	for _, identity := range changed {
		if note := current[identity]; note.ID == 0 {
			added = append(added, note)
		} else {
			edited = append(edited, note)
		}
	}
	return added, edited
}

func identify(note notes.Note) noteIdentity {
	return noteIdentity{lectureKey: note.LectureKey, createdAt: note.CreatedAt.UnixNano()}
}

func renamed(key string, keyRenames map[string]string) string {
	if to, found := keyRenames[key]; found {
		return to
	}
	return key
}
