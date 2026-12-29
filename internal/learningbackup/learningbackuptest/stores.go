package learningbackuptest

import (
	"context"
	"slices"
	"sync"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/learningbackup"
	"github.com/vukiman1/udemy-studio/internal/notes"
	"github.com/vukiman1/udemy-studio/internal/progress"
)

type LearningStore struct {
	mutex    sync.Mutex
	snapshot learningbackup.Snapshot
}

func NewLearningStore(snapshot learningbackup.Snapshot) *LearningStore {
	store := &LearningStore{}
	store.write(learningbackup.Changes{Progress: snapshot.Progress, NewNotes: snapshot.Notes})
	return store
}

func (store *LearningStore) SaveProgress(record progress.Record) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.write(learningbackup.Changes{Progress: []progress.Record{record}})
}

func (store *LearningStore) Snapshot(context.Context) (learningbackup.Snapshot, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return store.copied(), nil
}

func (store *LearningStore) Apply(_ context.Context, plan func(learningbackup.Snapshot) learningbackup.Changes) (learningbackup.Changes, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	changes := plan(store.copied())
	store.write(changes)
	return changes, nil
}

func (store *LearningStore) copied() learningbackup.Snapshot {
	return learningbackup.Snapshot{Progress: slices.Clone(store.snapshot.Progress), Notes: slices.Clone(store.snapshot.Notes)}
}

func (store *LearningStore) write(changes learningbackup.Changes) {
	for _, record := range changes.Progress {
		store.snapshot.Progress = slices.DeleteFunc(store.snapshot.Progress, func(known progress.Record) bool {
			return known.LectureKey == record.LectureKey
		})
		store.snapshot.Progress = append(store.snapshot.Progress, record)
	}
	for _, note := range changes.NewNotes {
		note.ID = int64(len(store.snapshot.Notes) + 1)
		store.snapshot.Notes = append(store.snapshot.Notes, note)
	}
	for _, note := range changes.EditedNotes {
		index := slices.IndexFunc(store.snapshot.Notes, func(known notes.Note) bool { return known.ID == note.ID })
		store.snapshot.Notes[index] = note
	}
}

type InstallationStore struct {
	mutex         sync.Mutex
	installations map[string]learningbackup.Installation
}

func (store *InstallationStore) Load(_ context.Context, email string) (learningbackup.Installation, bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	installation, found := store.installations[email]
	return installation, found, nil
}

func (store *InstallationStore) Save(_ context.Context, email string, installation learningbackup.Installation) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.installations == nil {
		store.installations = map[string]learningbackup.Installation{}
	}
	store.installations[email] = installation
	return nil
}

type Account struct {
	mutex sync.Mutex
	email string
}

func NewAccount(email string) *Account { return &Account{email: email} }

func (account *Account) Switch(email string) {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	account.email = email
}

func (account *Account) View(context.Context) (googleaccount.View, error) {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	if account.email == "" {
		return googleaccount.View{State: googleaccount.StateSignedOut}, nil
	}
	return googleaccount.View{State: googleaccount.StateSignedIn, Email: account.email}, nil
}
