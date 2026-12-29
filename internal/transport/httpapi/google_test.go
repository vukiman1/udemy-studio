package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/googleaccount/googleaccounttest"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

const (
	signInDeadline = 5 * time.Second
	signInPoll     = 10 * time.Millisecond
)

func newGoogleTestApp(t *testing.T, provider googleaccount.Provider, store googleaccount.SessionStore) testApp {
	t.Helper()
	service := googleaccount.NewService(googleaccount.Deps{Provider: provider, Sessions: store, Now: time.Now, Logger: slog.New(slog.DiscardHandler)})
	go func() { _ = service.Run(t.Context()) }()
	return newTestAppWithDeps(t, libraryFixture, func(deps *Deps) { deps.Google = service })
}

func googleAccountOf(t *testing.T, result response) gen.GoogleAccount {
	t.Helper()
	var account gen.GoogleAccount
	if err := json.Unmarshal(result.body, &account); err != nil {
		t.Fatalf("decode %s: %v", result.body, err)
	}
	return account
}

func TestSigningInToGoogleShowsTheCodeThenTheAccount(t *testing.T) {
	provider := googleaccounttest.NewProvider()
	app := newGoogleTestApp(t, provider, &googleaccounttest.MemoryStore{})
	started := app.do(t, http.MethodPost, "/api/google/sign-in", nil)
	account := googleAccountOf(t, started)
	if started.status != http.StatusAccepted || account.State != gen.GoogleWaiting ||
		valueOf(account.UserCode) != googleaccounttest.UserCode || valueOf(account.VerificationUrl) != googleaccounttest.VerificationURL {
		t.Fatalf("sign-in = %d %s, want the code to type", started.status, started.body)
	}
	if bytes.Contains(started.body, []byte(googleaccounttest.DeviceCode)) {
		t.Errorf("the device code left the server: %s", started.body)
	}
	provider.Approve <- googleaccounttest.NewTokens()
	for deadline := time.Now().Add(signInDeadline); account.State == gen.GoogleWaiting && time.Now().Before(deadline); time.Sleep(signInPoll) {
		account = googleAccountOf(t, app.do(t, http.MethodGet, "/api/google", nil))
	}
	if account.State != gen.GoogleSignedIn || valueOf(account.Email) != googleaccounttest.Email {
		t.Errorf("account after approval = %+v, want signed in", account)
	}
}

func TestUsageOfAnEndedGoogleSignInIsAConflict(t *testing.T) {
	provider, store := googleaccounttest.NewProvider(), &googleaccounttest.MemoryStore{}
	provider.RefreshErr = googleaccount.ErrSignInExpired
	if err := store.Save(t.Context(), googleaccount.Session{RefreshToken: secret.New("refresh"), Email: googleaccounttest.Email}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	app := newGoogleTestApp(t, provider, store)
	assertProblem(t, app.do(t, http.MethodGet, "/api/google/usage", nil), http.StatusConflict)
	if account := googleAccountOf(t, app.do(t, http.MethodGet, "/api/google", nil)); account.State != gen.GoogleExpired {
		t.Errorf("state = %s, want expired", account.State)
	}
}

func TestUsageWithoutAGoogleSignInIsEmpty(t *testing.T) {
	app := newGoogleTestApp(t, googleaccounttest.NewProvider(), &googleaccounttest.MemoryStore{})
	if result := app.do(t, http.MethodGet, "/api/google/usage", nil); result.status != http.StatusNoContent {
		t.Errorf("status = %d, want 204", result.status)
	}
}
