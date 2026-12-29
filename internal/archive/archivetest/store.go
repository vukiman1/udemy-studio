package archivetest

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/vukiman1/udemy-studio/internal/archive"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

type Store struct {
	mutex     sync.Mutex
	checksums map[string]map[string]archive.Checksum
	catalogs  map[string]map[string]archive.Catalog
}

func NewStore() *Store {
	return &Store{checksums: map[string]map[string]archive.Checksum{}, catalogs: map[string]map[string]archive.Catalog{}}
}

func (store *Store) Checksums(_ context.Context, courseID string) (map[string]archive.Checksum, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return maps.Clone(store.checksums[courseID]), nil
}

func (store *Store) SaveChecksum(_ context.Context, courseID, path string, checksum archive.Checksum) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.checksums[courseID] == nil {
		store.checksums[courseID] = map[string]archive.Checksum{}
	}
	store.checksums[courseID][path] = checksum
	return nil
}

func (store *Store) Archived(_ context.Context, email string) ([]archive.Catalog, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return slices.Collect(maps.Values(store.catalogs[email])), nil
}

func (store *Store) SaveArchived(ctx context.Context, email string, catalog archive.Catalog) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.catalogs[email] == nil {
		store.catalogs[email] = map[string]archive.Catalog{}
	}
	store.catalogs[email][catalog.Course.ID] = catalog
	return nil
}

func (store *Store) ForgetArchived(ctx context.Context, email, courseID string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	delete(store.catalogs[email], courseID)
	return nil
}

type Account struct {
	mutex     sync.Mutex
	email     string
	freeBytes int64
}

func NewAccount(email string, freeBytes int64) *Account {
	return &Account{email: email, freeBytes: freeBytes}
}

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

func (account *Account) Usage(context.Context) (googleaccount.Account, error) {
	account.mutex.Lock()
	defer account.mutex.Unlock()
	quota := account.freeBytes
	return googleaccount.Account{Email: account.email, QuotaBytes: &quota}, nil
}
