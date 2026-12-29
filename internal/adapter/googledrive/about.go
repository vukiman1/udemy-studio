package googledrive

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	aboutFields    = "user(emailAddress),storageQuota(limit,usage)"
	maxAnswerBytes = 1 << 20

	reasonDriveFull   = "storageQuotaExceeded"
	reasonFlaggedFile = "cannotDownloadAbusiveFile"
)

var (
	driveDisabledReasons = []string{"accessNotConfigured", "SERVICE_DISABLED"}
	rateLimitReasons     = []string{"rateLimitExceeded", "userRateLimitExceeded"}
)

type aboutAnswer struct {
	User struct {
		EmailAddress string `json:"emailAddress"`
	} `json:"user"`
	StorageQuota struct {
		Limit *int64 `json:"limit,string"`
		Usage int64  `json:"usage,string"`
	} `json:"storageQuota"`
}

type driveFailure struct {
	Error struct {
		Errors  []failureReason `json:"errors"`
		Details []failureReason `json:"details"`
	} `json:"error"`
}

type failureReason struct {
	Reason string `json:"reason"`
}

func (provider *Provider) Account(ctx context.Context, accessToken secret.Secret) (googleaccount.Account, error) {
	address := provider.driveURL + "/about?" + url.Values{"fields": {aboutFields}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return googleaccount.Account{}, fmt.Errorf("build the Drive account request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+accessToken.Reveal())
	response, err := provider.http.Do(request)
	if err != nil {
		return googleaccount.Account{}, unreachable(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return googleaccount.Account{}, unreachable(err)
	}
	if response.StatusCode != http.StatusOK {
		return googleaccount.Account{}, nameDriveError(response.StatusCode, body)
	}
	var answer aboutAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return googleaccount.Account{}, fmt.Errorf("decode the Drive account: %w", err)
	}
	return googleaccount.Account{
		Email:      answer.User.EmailAddress,
		UsedBytes:  answer.StorageQuota.Usage,
		QuotaBytes: answer.StorageQuota.Limit,
	}, nil
}

func nameDriveError(status int, body []byte) error {
	if status == http.StatusUnauthorized {
		return googleaccount.ErrTokenRejected
	}
	reasons := driveFailureReasons(body)
	if status == http.StatusForbidden && containsAny(reasons, driveDisabledReasons) {
		return googleaccount.ErrDriveDisabled
	}
	if slices.Contains(reasons, reasonDriveFull) {
		return googleaccount.ErrDriveFull
	}
	if slices.Contains(reasons, reasonFlaggedFile) {
		return errFlaggedFile
	}
	if containsAny(reasons, rateLimitReasons) {
		return refusedRequest(http.StatusTooManyRequests, reasons[0])
	}
	if len(reasons) == 0 {
		return refusedRequest(status, "")
	}
	return refusedRequest(status, reasons[0])
}

func driveFailureReasons(body []byte) []string {
	var failure driveFailure
	if json.Unmarshal(body, &failure) != nil {
		return nil
	}
	var reasons []string
	for _, entry := range slices.Concat(failure.Error.Errors, failure.Error.Details) {
		if entry.Reason != "" {
			reasons = append(reasons, entry.Reason)
		}
	}
	return reasons
}

func containsAny(reasons, wanted []string) bool {
	return slices.ContainsFunc(reasons, func(reason string) bool { return slices.Contains(wanted, reason) })
}
