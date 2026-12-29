package httpapi

import (
	"context"
	"errors"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/transport/httpapi/gen"
)

func (server apiServer) GetGoogleAccount(ctx context.Context, _ gen.GetGoogleAccountRequestObject) (gen.GetGoogleAccountResponseObject, error) {
	view, err := server.deps.Google.View(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetGoogleAccount200JSONResponse(toGoogleAccount(view)), nil
}

func (server apiServer) SignOutOfGoogle(ctx context.Context, _ gen.SignOutOfGoogleRequestObject) (gen.SignOutOfGoogleResponseObject, error) {
	if err := server.deps.Google.SignOut(ctx); err != nil {
		return nil, err
	}
	return gen.SignOutOfGoogle204Response{}, nil
}

func (server apiServer) StartGoogleSignIn(ctx context.Context, _ gen.StartGoogleSignInRequestObject) (gen.StartGoogleSignInResponseObject, error) {
	view, err := server.deps.Google.StartSignIn(ctx)
	switch {
	case err == nil:
		return gen.StartGoogleSignIn202JSONResponse(toGoogleAccount(view)), nil
	case isGoogleConflict(err):
		return gen.StartGoogleSignIn409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.StartGoogleSignIn502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func (server apiServer) CancelGoogleSignIn(_ context.Context, _ gen.CancelGoogleSignInRequestObject) (gen.CancelGoogleSignInResponseObject, error) {
	server.deps.Google.CancelSignIn()
	return gen.CancelGoogleSignIn204Response{}, nil
}

func (server apiServer) GetGoogleUsage(ctx context.Context, _ gen.GetGoogleUsageRequestObject) (gen.GetGoogleUsageResponseObject, error) {
	account, err := server.deps.Google.Usage(ctx)
	switch {
	case err == nil:
		return gen.GetGoogleUsage200JSONResponse{UsedBytes: account.UsedBytes, QuotaBytes: account.QuotaBytes}, nil
	case errors.Is(err, googleaccount.ErrNotSignedIn):
		return gen.GetGoogleUsage204Response{}, nil
	case isGoogleConflict(err):
		return gen.GetGoogleUsage409ApplicationProblemPlusJSONResponse{ConflictApplicationProblemPlusJSONResponse: conflict(err)}, nil
	case isGoogleFailure(err):
		return gen.GetGoogleUsage502ApplicationProblemPlusJSONResponse{ProviderUnreachableApplicationProblemPlusJSONResponse: providerUnreachable(err)}, nil
	default:
		return nil, err
	}
}

func isGoogleConflict(err error) bool {
	return errors.Is(err, googleaccount.ErrUnavailable) ||
		errors.Is(err, googleaccount.ErrAlreadySignedIn) ||
		errors.Is(err, googleaccount.ErrNotSignedIn) ||
		errors.Is(err, googleaccount.ErrSignInExpired)
}

func isGoogleFailure(err error) bool {
	return errors.Is(err, googleaccount.ErrUnreachable) ||
		errors.Is(err, googleaccount.ErrRefused) ||
		errors.Is(err, googleaccount.ErrClientRejected) ||
		errors.Is(err, googleaccount.ErrDriveDisabled) ||
		errors.Is(err, googleaccount.ErrDriveFull) ||
		errors.Is(err, googleaccount.ErrTokenRejected)
}

func toGoogleAccount(view googleaccount.View) gen.GoogleAccount {
	account := gen.GoogleAccount{State: gen.GoogleAccountState(view.State)}
	if view.Email != "" {
		account.Email = &view.Email
	}
	if view.Code != nil {
		account.UserCode, account.VerificationUrl = &view.Code.UserCode, &view.Code.VerificationURL
	}
	if view.Failure != "" {
		account.Failure = &view.Failure
	}
	return account
}
