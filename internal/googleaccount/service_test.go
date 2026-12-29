package googleaccount_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/googleaccount/googleaccounttest"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

func newService(provider googleaccount.Provider, store googleaccount.SessionStore) *googleaccount.Service {
	return googleaccount.NewService(googleaccount.Deps{Provider: provider, Sessions: store, Now: time.Now, Logger: slog.New(slog.DiscardHandler)})
}

func startService(t *testing.T, provider googleaccount.Provider, store googleaccount.SessionStore) *googleaccount.Service {
	t.Helper()
	service := newService(provider, store)
	go func() { _ = service.Run(t.Context()) }()
	return service
}

func signedInStore(t *testing.T) *googleaccounttest.MemoryStore {
	t.Helper()
	store := &googleaccounttest.MemoryStore{}
	session := googleaccount.Session{RefreshToken: secret.New("refresh"), Email: googleaccounttest.Email}
	if err := store.Save(t.Context(), session); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return store
}

func startSignIn(t *testing.T, service *googleaccount.Service) googleaccount.View {
	t.Helper()
	view, err := service.StartSignIn(t.Context())
	if err != nil {
		t.Fatalf("StartSignIn: %v", err)
	}
	return view
}

func viewOf(t *testing.T, service *googleaccount.Service) googleaccount.View {
	t.Helper()
	view, err := service.View(t.Context())
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	return view
}

func TestApprovalSignsInAndSurvivesARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider, store := googleaccounttest.NewProvider(), &googleaccounttest.MemoryStore{}
		service := startService(t, provider, store)
		waiting := startSignIn(t, service)
		if waiting.State != googleaccount.StateWaiting || waiting.Code == nil || waiting.Code.UserCode != googleaccounttest.UserCode {
			t.Fatalf("view after StartSignIn = %+v, want the code to type", waiting)
		}
		provider.Approve <- googleaccounttest.NewTokens()
		synctest.Wait()
		for name, current := range map[string]*googleaccount.Service{"same process": service, "after a restart": newService(provider, store)} {
			view := viewOf(t, current)
			if view.State != googleaccount.StateSignedIn || view.Email != googleaccounttest.Email {
				t.Errorf("%s: view = %+v, want signed in", name, view)
			}
		}
		if _, err := service.StartSignIn(t.Context()); !errors.Is(err, googleaccount.ErrAlreadySignedIn) {
			t.Errorf("StartSignIn while signed in = %v, want ErrAlreadySignedIn", err)
		}
	})
}

func TestCancellingWhileGoogleApprovesDoesNotSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider, store := googleaccounttest.NewProvider(), &googleaccounttest.MemoryStore{}
		service := startService(t, provider, store)
		provider.OnAccount = service.CancelSignIn
		startSignIn(t, service)
		provider.Approve <- googleaccounttest.NewTokens()
		synctest.Wait()
		if view := viewOf(t, service); view.State != googleaccount.StateSignedOut || view.Failure != "" {
			t.Errorf("view = %+v, want signed out without a failure", view)
		}
		if _, found, _ := store.Load(t.Context()); found {
			t.Error("a cancelled sign-in was saved")
		}
	})
}

func TestSigningInAgainAfterCancellingUsesANewCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider := googleaccounttest.NewProvider()
		service := startService(t, provider, &googleaccounttest.MemoryStore{})
		startSignIn(t, service)
		synctest.Wait()
		service.CancelSignIn()
		startSignIn(t, service)
		provider.Approve <- googleaccounttest.NewTokens()
		synctest.Wait()
		if view := viewOf(t, service); view.State != googleaccount.StateSignedIn || provider.CodeRequests.Load() != 2 {
			t.Errorf("view = %+v after %d codes, want signed in with the second", view, provider.CodeRequests.Load())
		}
	})
}

func TestStartingTwiceKeepsTheSameCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider := googleaccounttest.NewProvider()
		service := startService(t, provider, &googleaccounttest.MemoryStore{})
		startSignIn(t, service)
		if view := startSignIn(t, service); view.State != googleaccount.StateWaiting || provider.CodeRequests.Load() != 1 {
			t.Errorf("view = %+v after %d codes, want one code", view, provider.CodeRequests.Load())
		}
	})
}

func TestAFailedAccountLookupLeavesNobodySignedIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider, store := googleaccounttest.NewProvider(), &googleaccounttest.MemoryStore{}
		provider.AccountErr = googleaccount.ErrDriveDisabled
		service := startService(t, provider, store)
		startSignIn(t, service)
		provider.Approve <- googleaccounttest.NewTokens()
		synctest.Wait()
		if view := viewOf(t, service); view.State != googleaccount.StateSignedOut || view.Failure != googleaccount.ErrDriveDisabled.Error() {
			t.Errorf("view = %+v, want signed out with the reason", view)
		}
		if _, found, _ := store.Load(t.Context()); found {
			t.Error("a failed sign-in was saved")
		}
	})
}

func TestALostConnectionAfterApprovalStillSignsIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider := googleaccounttest.NewProvider()
		provider.AccountErr = googleaccount.ErrUnreachable
		lookups := 0
		provider.OnAccount = func() {
			if lookups++; lookups > 1 {
				provider.AccountErr = nil
			}
		}
		service := startService(t, provider, &googleaccounttest.MemoryStore{})
		startSignIn(t, service)
		provider.Approve <- googleaccounttest.NewTokens()
		synctest.Wait()
		if view := viewOf(t, service); view.State != googleaccount.StateWaiting {
			t.Fatalf("view while Google is unreachable = %+v, want still waiting", view)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if view := viewOf(t, service); view.State != googleaccount.StateSignedIn {
			t.Errorf("view after Google is back = %+v, want signed in", view)
		}
	})
}

func TestAConnectionThatNeverReturnsEndsTheSignInWithItsCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider := googleaccounttest.NewProvider()
		provider.AccountErr = googleaccount.ErrUnreachable
		service := startService(t, provider, &googleaccounttest.MemoryStore{})
		waiting := startSignIn(t, service)
		provider.Approve <- googleaccounttest.NewTokens()
		time.Sleep(time.Until(waiting.Code.ExpiresAt) + time.Minute)
		synctest.Wait()
		if view := viewOf(t, service); view.State != googleaccount.StateSignedOut || view.Failure != googleaccount.ErrUnreachable.Error() {
			t.Errorf("view after the code expired = %+v, want signed out with the reason", view)
		}
	})
}

func TestTheAccessTokenIsReusedUntilItIsAboutToExpire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider := googleaccounttest.NewProvider()
		service := newService(provider, signedInStore(t))
		for _, step := range []struct {
			wait time.Duration
			want int64
		}{{0, 1}, {0, 1}, {googleaccounttest.AccessLifetime - 30*time.Second, 2}} {
			time.Sleep(step.wait)
			if _, err := service.AccessToken(t.Context()); err != nil {
				t.Fatalf("AccessToken: %v", err)
			}
			if got := provider.Refreshes.Load(); got != step.want {
				t.Errorf("refreshes = %d, want %d", got, step.want)
			}
		}
	})
}

func TestARevokedSignInAsksToSignInAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		provider := googleaccounttest.NewProvider()
		service := startService(t, provider, signedInStore(t))
		if _, err := service.AccessToken(t.Context()); err != nil {
			t.Fatalf("AccessToken: %v", err)
		}
		provider.AccountErr, provider.RefreshErr = googleaccount.ErrTokenRejected, googleaccount.ErrSignInExpired
		if _, err := service.Usage(t.Context()); !errors.Is(err, googleaccount.ErrSignInExpired) {
			t.Errorf("Usage = %v, want ErrSignInExpired", err)
		}
		if view := viewOf(t, service); view.State != googleaccount.StateExpired || view.Email != googleaccounttest.Email {
			t.Errorf("view = %+v, want expired with the email kept", view)
		}
		if view := startSignIn(t, service); view.State != googleaccount.StateWaiting {
			t.Errorf("view after signing in again = %+v, want waiting", view)
		}
	})
}

func TestSigningOutForgetsTheSession(t *testing.T) {
	service := newService(googleaccounttest.NewProvider(), signedInStore(t))
	if _, err := service.AccessToken(t.Context()); err != nil {
		t.Fatalf("AccessToken: %v", err)
	}
	if err := service.SignOut(t.Context()); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if view := viewOf(t, service); view.State != googleaccount.StateSignedOut {
		t.Errorf("view = %+v, want signed out", view)
	}
	if _, err := service.AccessToken(t.Context()); !errors.Is(err, googleaccount.ErrNotSignedIn) {
		t.Errorf("AccessToken = %v, want ErrNotSignedIn", err)
	}
}

func TestSigningOutDuringARenewalDropsTheRenewedToken(t *testing.T) {
	provider := googleaccounttest.NewProvider()
	service := newService(provider, signedInStore(t))
	provider.OnRefresh = func() {
		if err := service.SignOut(t.Context()); err != nil {
			t.Errorf("SignOut: %v", err)
		}
	}
	if _, err := service.AccessToken(t.Context()); !errors.Is(err, googleaccount.ErrNotSignedIn) {
		t.Errorf("AccessToken = %v, want ErrNotSignedIn", err)
	}
}

func TestWithoutAGoogleClientSignInIsUnavailable(t *testing.T) {
	service := newService(nil, &googleaccounttest.MemoryStore{})
	if view := viewOf(t, service); view.State != googleaccount.StateUnavailable {
		t.Errorf("view = %+v, want unavailable", view)
	}
	if _, err := service.StartSignIn(t.Context()); !errors.Is(err, googleaccount.ErrUnavailable) {
		t.Errorf("StartSignIn = %v, want ErrUnavailable", err)
	}
}

func TestARejectedTokenIsRenewedOnce(t *testing.T) {
	cases := map[string]struct {
		rejections int
		want       error
		calls      int
	}{
		"accepted after renewal": {rejections: 1, want: nil, calls: 2},
		"rejected every time":    {rejections: 9, want: googleaccount.ErrTokenRejected, calls: 2},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			provider := googleaccounttest.NewProvider()
			calls := 0
			err := newService(provider, signedInStore(t)).WithAccessToken(t.Context(), func(context.Context, secret.Secret) error {
				calls++
				if calls <= testCase.rejections {
					return googleaccount.ErrTokenRejected
				}
				return nil
			})
			if !errors.Is(err, testCase.want) || calls != testCase.calls || provider.Refreshes.Load() != 2 {
				t.Errorf("err = %v after %d calls and %d refreshes", err, calls, provider.Refreshes.Load())
			}
		})
	}
}
