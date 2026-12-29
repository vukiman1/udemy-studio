package googleaccount

import (
	"context"
	"errors"
	"time"

	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

type State string

const (
	StateUnavailable State = "unavailable"
	StateSignedOut   State = "signed_out"
	StateWaiting     State = "waiting"
	StateSignedIn    State = "signed_in"
	StateExpired     State = "expired"
)

var (
	ErrUnavailable       = errors.New("signing in to Google is not set up on this server")
	ErrAlreadySignedIn   = errors.New("already signed in to Google; sign out first")
	ErrNotSignedIn       = errors.New("not signed in to Google")
	ErrSignInExpired     = errors.New("the sign-in was ended by Google; sign in again")
	ErrDenied            = errors.New("access was refused on the Google page")
	ErrCodeExpired       = errors.New("the code expired; sign in again")
	ErrDriveNotAllowed   = errors.New("access to Drive was not allowed; sign in again and allow it")
	ErrClientRejected    = errors.New("the client ID or secret was rejected by Google")
	ErrDriveDisabled     = errors.New("the Google Drive API is not enabled for this Google app")
	ErrDriveFull         = errors.New("no space left on Google Drive")
	ErrUnreachable       = errors.New("could not reach Google")
	ErrRefused           = errors.New("the request was refused by Google")
	ErrTokenRejected     = errors.New("the access token was rejected by Google")
	ErrUnreadableSession = errors.New("the saved Google sign-in cannot be read")
)

type Code struct {
	DeviceCode      secret.Secret
	UserCode        string
	VerificationURL string
	ExpiresAt       time.Time
	Interval        time.Duration
}

type Tokens struct {
	Access    secret.Secret
	Refresh   secret.Secret
	ExpiresAt time.Time
}

type Account struct {
	Email      string
	UsedBytes  int64
	QuotaBytes *int64
}

type Session struct {
	RefreshToken secret.Secret
	Email        string
}

type View struct {
	State   State
	Email   string
	Code    *Code
	Failure string
}

type Provider interface {
	RequestCode(ctx context.Context) (Code, error)
	AwaitApproval(ctx context.Context, code Code) (Tokens, error)
	Refresh(ctx context.Context, refreshToken secret.Secret) (Tokens, error)
	Account(ctx context.Context, accessToken secret.Secret) (Account, error)
}

type SessionStore interface {
	Load(ctx context.Context) (Session, bool, error)
	Save(ctx context.Context, session Session) error
	Delete(ctx context.Context) error
}
