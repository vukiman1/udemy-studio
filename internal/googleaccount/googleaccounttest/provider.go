package googleaccounttest

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	UserCode        = "GQVQ-JKEC"
	DeviceCode      = "device-code-kept-on-the-server"
	VerificationURL = "https://www.google.com/device"
	Email           = "learner@example.com"
	AccessLifetime  = time.Hour
	codeLifetime    = 30 * time.Minute
)

type Provider struct {
	Approve      chan googleaccount.Tokens
	AccountErr   error
	RefreshErr   error
	OnAccount    func()
	OnRefresh    func()
	CodeRequests atomic.Int64
	Refreshes    atomic.Int64
}

func NewProvider() *Provider {
	return &Provider{Approve: make(chan googleaccount.Tokens, 1)}
}

func NewTokens() googleaccount.Tokens {
	return googleaccount.Tokens{Access: secret.New("access"), Refresh: secret.New("refresh"), ExpiresAt: time.Now().Add(AccessLifetime)}
}

func (provider *Provider) RequestCode(context.Context) (googleaccount.Code, error) {
	provider.CodeRequests.Add(1)
	return googleaccount.Code{
		DeviceCode:      secret.New(DeviceCode),
		UserCode:        UserCode,
		VerificationURL: VerificationURL,
		ExpiresAt:       time.Now().Add(codeLifetime),
	}, nil
}

func (provider *Provider) AwaitApproval(ctx context.Context, _ googleaccount.Code) (googleaccount.Tokens, error) {
	select {
	case <-ctx.Done():
		return googleaccount.Tokens{}, ctx.Err()
	case tokens := <-provider.Approve:
		return tokens, nil
	}
}

func (provider *Provider) Refresh(context.Context, secret.Secret) (googleaccount.Tokens, error) {
	provider.Refreshes.Add(1)
	if provider.OnRefresh != nil {
		provider.OnRefresh()
	}
	if provider.RefreshErr != nil {
		return googleaccount.Tokens{}, provider.RefreshErr
	}
	return NewTokens(), nil
}

func (provider *Provider) Account(context.Context, secret.Secret) (googleaccount.Account, error) {
	if provider.OnAccount != nil {
		provider.OnAccount()
	}
	if provider.AccountErr != nil {
		return googleaccount.Account{}, provider.AccountErr
	}
	return googleaccount.Account{Email: Email, UsedBytes: 40_802_189_312}, nil
}
