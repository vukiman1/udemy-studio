package googleaccount

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	tokenRenewalMargin = time.Minute
	accountRetryDelay  = 5 * time.Second
)

type Deps struct {
	Provider Provider
	Sessions SessionStore
	Now      func() time.Time
	Logger   *slog.Logger
}

type attempt struct {
	code   Code
	cancel context.CancelFunc
}

type Service struct {
	deps     Deps
	wake     chan struct{}
	starting sync.Mutex
	renewing sync.Mutex

	mutex     sync.Mutex
	attempt   *attempt
	access    Tokens
	isExpired bool
	failure   string
}

func NewService(deps Deps) *Service {
	return &Service{deps: deps, wake: make(chan struct{}, 1)}
}

func (service *Service) View(ctx context.Context) (View, error) {
	if service.deps.Provider == nil {
		return View{State: StateUnavailable}, nil
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	return service.viewLocked(ctx)
}

func (service *Service) viewLocked(ctx context.Context) (View, error) {
	session, found, err := service.load(ctx)
	if err != nil {
		return View{}, err
	}
	view := View{Email: session.Email, Failure: service.failure}
	switch {
	case service.attempt != nil:
		code := service.attempt.code
		view.State, view.Code = StateWaiting, &code
	case !found:
		view.State = StateSignedOut
	case service.isExpired:
		view.State = StateExpired
	default:
		view.State = StateSignedIn
	}
	return view, nil
}

func (service *Service) StartSignIn(ctx context.Context) (View, error) {
	if service.deps.Provider == nil {
		return View{}, ErrUnavailable
	}
	service.starting.Lock()
	defer service.starting.Unlock()
	view, err := service.View(ctx)
	if err != nil {
		return View{}, err
	}
	if view.State == StateWaiting {
		return view, nil
	}
	if view.State == StateSignedIn {
		return View{}, ErrAlreadySignedIn
	}
	code, err := service.deps.Provider.RequestCode(ctx)
	if err != nil {
		return View{}, err
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	service.attempt, service.failure = &attempt{code: code}, ""
	select {
	case service.wake <- struct{}{}:
	default:
	}
	return service.viewLocked(ctx)
}

func (service *Service) CancelSignIn() {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	service.cancelLocked()
}

func (service *Service) cancelLocked() {
	if service.attempt == nil {
		return
	}
	if service.attempt.cancel != nil {
		service.attempt.cancel()
	}
	service.attempt = nil
}

func (service *Service) SignOut(ctx context.Context) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if err := service.deps.Sessions.Delete(ctx); err != nil {
		return err
	}
	service.cancelLocked()
	service.access, service.isExpired, service.failure = Tokens{}, false, ""
	return nil
}

func (service *Service) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-service.wake:
			service.awaitApproval(ctx)
		}
	}
}

func (service *Service) awaitApproval(ctx context.Context) {
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	current := service.begin(cancel)
	if current == nil {
		return
	}
	tokens, err := service.deps.Provider.AwaitApproval(attemptCtx, current.code)
	if err != nil {
		service.finish(attemptCtx, current, Tokens{}, Account{}, err)
		return
	}
	account, err := service.approvedAccount(attemptCtx, tokens.Access, current.code.ExpiresAt)
	service.finish(attemptCtx, current, tokens, account, err)
}

func (service *Service) approvedAccount(ctx context.Context, access secret.Secret, codeExpiresAt time.Time) (Account, error) {
	for {
		account, err := service.deps.Provider.Account(ctx, access)
		if !errors.Is(err, ErrUnreachable) || !service.deps.Now().Before(codeExpiresAt) {
			return account, err
		}
		select {
		case <-ctx.Done():
			return Account{}, ctx.Err()
		case <-time.After(accountRetryDelay):
		}
	}
}

func (service *Service) begin(cancel context.CancelFunc) *attempt {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.attempt != nil {
		service.attempt.cancel = cancel
	}
	return service.attempt
}

func (service *Service) finish(ctx context.Context, finished *attempt, tokens Tokens, account Account, err error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.attempt != finished {
		return
	}
	service.attempt = nil
	if err == nil {
		err = service.deps.Sessions.Save(ctx, Session{RefreshToken: tokens.Refresh, Email: account.Email})
	}
	if err != nil {
		service.deps.Logger.Warn("signing in to Google failed", "err", err)
		service.failure = err.Error()
		return
	}
	service.access, service.isExpired = tokens, false
}

func (service *Service) AccessToken(ctx context.Context) (secret.Secret, error) {
	if service.deps.Provider == nil {
		return secret.Secret{}, ErrUnavailable
	}
	service.renewing.Lock()
	defer service.renewing.Unlock()
	session, access, err := service.current(ctx)
	if err != nil || !access.IsZero() {
		return access, err
	}
	tokens, err := service.deps.Provider.Refresh(ctx, session.RefreshToken)
	return service.keep(ctx, session, tokens, err)
}

func (service *Service) current(ctx context.Context) (Session, secret.Secret, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	session, found, err := service.load(ctx)
	if err != nil {
		return Session{}, secret.Secret{}, err
	}
	if !found {
		return Session{}, secret.Secret{}, ErrNotSignedIn
	}
	if service.isExpired {
		return Session{}, secret.Secret{}, ErrSignInExpired
	}
	if service.access.ExpiresAt.Sub(service.deps.Now()) < tokenRenewalMargin {
		return session, secret.Secret{}, nil
	}
	return session, service.access.Access, nil
}

func (service *Service) keep(ctx context.Context, renewed Session, tokens Tokens, renewErr error) (secret.Secret, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	session, _, err := service.load(ctx)
	if err != nil {
		return secret.Secret{}, err
	}
	if session.RefreshToken != renewed.RefreshToken {
		return secret.Secret{}, ErrNotSignedIn
	}
	if renewErr != nil {
		service.isExpired = errors.Is(renewErr, ErrSignInExpired)
		return secret.Secret{}, renewErr
	}
	service.access = tokens
	return tokens.Access, nil
}

func (service *Service) Usage(ctx context.Context) (Account, error) {
	var account Account
	err := service.WithAccessToken(ctx, func(ctx context.Context, access secret.Secret) error {
		var err error
		account, err = service.deps.Provider.Account(ctx, access)
		return err
	})
	return account, err
}

func (service *Service) WithAccessToken(ctx context.Context, call func(context.Context, secret.Secret) error) error {
	err := service.callWithToken(ctx, call)
	if !errors.Is(err, ErrTokenRejected) {
		return err
	}
	service.forgetAccessToken()
	return service.callWithToken(ctx, call)
}

func (service *Service) callWithToken(ctx context.Context, call func(context.Context, secret.Secret) error) error {
	access, err := service.AccessToken(ctx)
	if err != nil {
		return err
	}
	return call(ctx, access)
}

func (service *Service) forgetAccessToken() {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	service.access = Tokens{}
}

func (service *Service) load(ctx context.Context) (Session, bool, error) {
	session, found, err := service.deps.Sessions.Load(ctx)
	if errors.Is(err, ErrUnreadableSession) {
		service.deps.Logger.Warn("saved Google sign-in ignored", "err", err)
		return Session{}, false, nil
	}
	return session, found, err
}
