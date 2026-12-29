package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vukiman1/udemy-studio/internal/adapter/sqlite/gen"
	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/sealedbox"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const googleSessionSetting = "google_session"

type sealedGoogleSession struct {
	RefreshToken string `json:"refreshToken"` //nolint:gosec // reason: the whole row is sealed before it is stored
	Email        string `json:"email"`
}

type GoogleSessionStore struct {
	queries *gen.Queries
	box     *sealedbox.Box
}

func NewGoogleSessionStore(database *sql.DB, box *sealedbox.Box) *GoogleSessionStore {
	return &GoogleSessionStore{queries: gen.New(database), box: box}
}

func (store *GoogleSessionStore) Load(ctx context.Context) (googleaccount.Session, bool, error) {
	sealed, err := store.queries.GetSetting(ctx, googleSessionSetting)
	if errors.Is(err, sql.ErrNoRows) {
		return googleaccount.Session{}, false, nil
	}
	if err != nil {
		return googleaccount.Session{}, false, fmt.Errorf("read setting %s: %w", googleSessionSetting, err)
	}
	plain, err := store.box.Open(sealed, googleSessionSetting)
	if err != nil {
		return googleaccount.Session{}, false, fmt.Errorf("%w: %w", googleaccount.ErrUnreadableSession, err)
	}
	var stored sealedGoogleSession
	if err := json.Unmarshal(plain, &stored); err != nil {
		return googleaccount.Session{}, false, fmt.Errorf("decode setting %s: %w", googleSessionSetting, err)
	}
	return googleaccount.Session{RefreshToken: secret.New(stored.RefreshToken), Email: stored.Email}, true, nil
}

func (store *GoogleSessionStore) Save(ctx context.Context, session googleaccount.Session) error {
	plain, err := json.Marshal(sealedGoogleSession{RefreshToken: session.RefreshToken.Reveal(), Email: session.Email})
	if err != nil {
		return fmt.Errorf("encode setting %s: %w", googleSessionSetting, err)
	}
	sealed, err := store.box.Seal(plain, googleSessionSetting)
	if err != nil {
		return err
	}
	if err := store.queries.PutSetting(ctx, gen.PutSettingParams{Key: googleSessionSetting, Value: sealed}); err != nil {
		return fmt.Errorf("save setting %s: %w", googleSessionSetting, err)
	}
	return nil
}

func (store *GoogleSessionStore) Delete(ctx context.Context) error {
	if err := store.queries.DeleteSetting(ctx, googleSessionSetting); err != nil {
		return fmt.Errorf("delete setting %s: %w", googleSessionSetting, err)
	}
	return nil
}
