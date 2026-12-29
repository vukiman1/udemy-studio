package googleaccounttest

import (
	"context"
	"sync"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

type MemoryStore struct {
	mutex   sync.Mutex
	session *googleaccount.Session
}

func (store *MemoryStore) Load(context.Context) (googleaccount.Session, bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.session == nil {
		return googleaccount.Session{}, false, nil
	}
	return *store.session, true, nil
}

func (store *MemoryStore) Save(_ context.Context, session googleaccount.Session) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.session = &session
	return nil
}

func (store *MemoryStore) Delete(context.Context) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.session = nil
	return nil
}
