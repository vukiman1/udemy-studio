package googledrive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	driveFileScope = "https://www.googleapis.com/auth/drive.file"
	requestTimeout = 30 * time.Second

	codeAccessDenied  = "access_denied"
	codeExpiredToken  = "expired_token"
	codeInvalidGrant  = "invalid_grant"
	codeInvalidClient = "invalid_client"
)

type Client struct {
	ID     string
	Secret secret.Secret
}

type Endpoints struct {
	DeviceCode string
	Token      string
	Drive      string
	Upload     string
}

var GoogleEndpoints = Endpoints{ //nolint:gosec // reason: public addresses, the word Token looks like a credential
	DeviceCode: "https://oauth2.googleapis.com/device/code",
	Token:      "https://oauth2.googleapis.com/token",
	Drive:      "https://www.googleapis.com/drive/v3",
	Upload:     "https://www.googleapis.com/upload/drive/v3",
}

type Provider struct {
	config   *oauth2.Config
	driveURL string
	http     *http.Client
}

func New(client Client, endpoints Endpoints) *Provider {
	return &Provider{
		config: &oauth2.Config{
			ClientID:     client.ID,
			ClientSecret: client.Secret.Reveal(),
			Scopes:       []string{driveFileScope},
			Endpoint: oauth2.Endpoint{
				DeviceAuthURL: endpoints.DeviceCode,
				TokenURL:      endpoints.Token,
				AuthStyle:     oauth2.AuthStyleInParams,
			},
		},
		driveURL: endpoints.Drive,
		http:     &http.Client{Timeout: requestTimeout},
	}
}

func (provider *Provider) RequestCode(ctx context.Context) (googleaccount.Code, error) {
	device, err := provider.config.DeviceAuth(provider.withClient(ctx))
	if err != nil {
		return googleaccount.Code{}, nameError(err, nil)
	}
	return googleaccount.Code{
		DeviceCode:      secret.New(device.DeviceCode),
		UserCode:        device.UserCode,
		VerificationURL: device.VerificationURI,
		ExpiresAt:       device.Expiry,
		Interval:        time.Duration(device.Interval) * time.Second,
	}, nil
}

func (provider *Provider) AwaitApproval(ctx context.Context, code googleaccount.Code) (googleaccount.Tokens, error) {
	device := &oauth2.DeviceAuthResponse{
		DeviceCode: code.DeviceCode.Reveal(),
		Expiry:     code.ExpiresAt,
		Interval:   int64(code.Interval / time.Second),
	}
	for {
		token, err := provider.config.DeviceAccessToken(provider.withClient(ctx), device)
		switch {
		case err == nil:
			return approvedTokens(token)
		case ctx.Err() != nil:
			return googleaccount.Tokens{}, ctx.Err()
		case !time.Now().Before(code.ExpiresAt):
			return googleaccount.Tokens{}, googleaccount.ErrCodeExpired
		case !isTemporary(err):
			return googleaccount.Tokens{}, nameError(err, googleaccount.ErrCodeExpired)
		}
	}
}

func (provider *Provider) Refresh(ctx context.Context, refreshToken secret.Secret) (googleaccount.Tokens, error) {
	expired := &oauth2.Token{RefreshToken: refreshToken.Reveal()}
	token, err := provider.config.TokenSource(provider.withClient(ctx), expired).Token()
	if err != nil {
		return googleaccount.Tokens{}, nameError(err, googleaccount.ErrSignInExpired)
	}
	return toTokens(token), nil
}

func (provider *Provider) withClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, provider.http)
}

func approvedTokens(token *oauth2.Token) (googleaccount.Tokens, error) {
	granted, _ := token.Extra("scope").(string)
	if !slices.Contains(strings.Fields(granted), driveFileScope) {
		return googleaccount.Tokens{}, googleaccount.ErrDriveNotAllowed
	}
	return toTokens(token), nil
}

func toTokens(token *oauth2.Token) googleaccount.Tokens {
	return googleaccount.Tokens{
		Access:    secret.New(token.AccessToken),
		Refresh:   secret.New(token.RefreshToken),
		ExpiresAt: token.Expiry,
	}
}

func isTemporary(err error) bool {
	var refused *oauth2.RetrieveError
	return !errors.As(err, &refused) || refused.Response.StatusCode >= http.StatusInternalServerError
}

func nameError(err, invalidGrant error) error {
	var refused *oauth2.RetrieveError
	if !errors.As(err, &refused) {
		return unreachable(err)
	}
	switch refused.ErrorCode {
	case codeAccessDenied:
		return googleaccount.ErrDenied
	case codeExpiredToken:
		return googleaccount.ErrCodeExpired
	case codeInvalidClient:
		return googleaccount.ErrClientRejected
	case codeInvalidGrant:
		if invalidGrant != nil {
			return invalidGrant
		}
	}
	return refusedRequest(refused.Response.StatusCode, refused.ErrorCode)
}

func unreachable(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		err = failed.Err
	}
	return fmt.Errorf("%w: %w", googleaccount.ErrUnreachable, err)
}

func refusedRequest(status int, reason string) error {
	named := googleaccount.ErrRefused
	if status >= http.StatusInternalServerError || status == http.StatusTooManyRequests {
		named = googleaccount.ErrUnreachable
	}
	if reason == "" {
		return fmt.Errorf("%w: HTTP %d", named, status)
	}
	return fmt.Errorf("%w: HTTP %d %s", named, status, reason)
}
