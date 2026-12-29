package googledrive

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
	"github.com/vukiman1/udemy-studio/internal/platform/secret"
)

const (
	testClientID     = "client-id"
	testClientSecret = "client-secret-value"
	testDeviceCode   = "device-code-value"
	testRefreshToken = "refresh-token-value"
	testAccessToken  = "access-token-value"

	deviceReply  = `{"device_code":"` + testDeviceCode + `","user_code":"GQVQ-JKEC","verification_url":"https://www.google.com/device","expires_in":1800,"interval":1}`
	tokenReply   = `{"access_token":"` + testAccessToken + `","refresh_token":"` + testRefreshToken + `","expires_in":3600,"token_type":"Bearer","scope":"` + driveFileScope + `"}`
	pendingReply = `{"error":"authorization_pending"}`
)

type reply struct {
	status int
	body   string
	isCut  bool
}

type fakeGoogle struct {
	mutex   sync.Mutex
	replies map[string][]reply
	forms   []url.Values
}

func (google *fakeGoogle) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	google.mutex.Lock()
	defer google.mutex.Unlock()
	_ = request.ParseForm()
	google.forms = append(google.forms, request.PostForm)
	queue := google.replies[request.URL.Path]
	if len(queue) == 0 {
		http.Error(writer, "no reply left for "+request.URL.Path, http.StatusTeapot)
		return
	}
	google.replies[request.URL.Path] = queue[1:]
	if queue[0].isCut {
		connection, _, err := http.NewResponseController(writer).Hijack()
		if err == nil {
			_ = connection.Close()
		}
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(queue[0].status)
	_, _ = io.WriteString(writer, queue[0].body)
}

func newTestProvider(t *testing.T, replies map[string][]reply) (*Provider, *fakeGoogle) {
	t.Helper()
	google := &fakeGoogle{replies: replies}
	server := httptest.NewServer(google)
	t.Cleanup(server.Close)
	endpoints := Endpoints{DeviceCode: server.URL + "/device", Token: server.URL + "/token", Drive: server.URL + "/drive"}
	return New(Client{ID: testClientID, Secret: secret.New(testClientSecret)}, endpoints), google
}

func pendingCode() googleaccount.Code {
	return googleaccount.Code{DeviceCode: secret.New(testDeviceCode), ExpiresAt: time.Now().Add(time.Minute), Interval: time.Second}
}

func TestSignInWaitsForApprovalThenReturnsTokens(t *testing.T) {
	t.Parallel()
	provider, google := newTestProvider(t, map[string][]reply{
		"/device": {{status: http.StatusOK, body: deviceReply}},
		"/token":  {{status: http.StatusPreconditionRequired, body: pendingReply}, {status: http.StatusOK, body: tokenReply}},
	})
	code, err := provider.RequestCode(t.Context())
	if err != nil || code.UserCode != "GQVQ-JKEC" || code.VerificationURL != "https://www.google.com/device" {
		t.Fatalf("RequestCode = %+v, %v", code, err)
	}
	tokens, err := provider.AwaitApproval(t.Context(), code)
	if err != nil || tokens.Refresh.Reveal() != testRefreshToken || tokens.Access.Reveal() != testAccessToken {
		t.Fatalf("AwaitApproval = %+v, %v", tokens, err)
	}
	if scope := google.forms[0].Get("scope"); scope != driveFileScope {
		t.Errorf("requested scope = %q, want only drive.file", scope)
	}
	want := map[string]string{"client_id": testClientID, "client_secret": testClientSecret, "device_code": testDeviceCode}
	for field, value := range want {
		if got := google.forms[1].Get(field); got != value {
			t.Errorf("token request %s = %q, want %q", field, got, value)
		}
	}
}

func TestALostConnectionWhileWaitingDoesNotEndTheSignIn(t *testing.T) {
	t.Parallel()
	provider, _ := newTestProvider(t, map[string][]reply{
		"/token": {{isCut: true}, {status: http.StatusServiceUnavailable, body: "busy"}, {status: http.StatusOK, body: tokenReply}},
	})
	if _, err := provider.AwaitApproval(t.Context(), pendingCode()); err != nil {
		t.Errorf("AwaitApproval = %v, want the approval after the connection returned", err)
	}
}

func TestGoogleErrorsAreNamed(t *testing.T) {
	t.Parallel()
	await := func(ctx context.Context, provider *Provider) error {
		_, err := provider.AwaitApproval(ctx, pendingCode())
		return err
	}
	awaitExpired := func(ctx context.Context, provider *Provider) error {
		code := pendingCode()
		code.ExpiresAt = time.Now().Add(-time.Second)
		_, err := provider.AwaitApproval(ctx, code)
		return err
	}
	requestCode := func(ctx context.Context, provider *Provider) error {
		_, err := provider.RequestCode(ctx)
		return err
	}
	refresh := func(ctx context.Context, provider *Provider) error {
		_, err := provider.Refresh(ctx, secret.New(testRefreshToken))
		return err
	}
	account := func(ctx context.Context, provider *Provider) error {
		_, err := provider.Account(ctx, secret.New(testAccessToken))
		return err
	}
	leakyBody := testClientSecret + testRefreshToken + testDeviceCode
	cases := map[string]struct {
		path  string
		reply reply
		call  func(context.Context, *Provider) error
		want  error
	}{
		"refused on the Google page":    {"/token", reply{status: http.StatusForbidden, body: `{"error":"access_denied"}`}, await, googleaccount.ErrDenied},
		"code expired at Google":        {"/token", reply{status: http.StatusBadRequest, body: `{"error":"expired_token"}`}, await, googleaccount.ErrCodeExpired},
		"code no longer known":          {"/token", reply{status: http.StatusBadRequest, body: `{"error":"invalid_grant"}`}, await, googleaccount.ErrCodeExpired},
		"code expired here":             {"/token", reply{}, awaitExpired, googleaccount.ErrCodeExpired},
		"Drive left unticked":           {"/token", reply{status: http.StatusOK, body: `{"access_token":"a","refresh_token":"r","scope":"openid"}`}, await, googleaccount.ErrDriveNotAllowed},
		"wrong secret while waiting":    {"/token", reply{status: http.StatusUnauthorized, body: `{"error":"invalid_client"}`}, await, googleaccount.ErrClientRejected},
		"wrong client ID":               {"/device", reply{status: http.StatusUnauthorized, body: `{"error":"invalid_client"}`}, requestCode, googleaccount.ErrClientRejected},
		"device endpoint down":          {"/device", reply{status: http.StatusBadGateway, body: leakyBody}, requestCode, googleaccount.ErrUnreachable},
		"session revoked":               {"/token", reply{status: http.StatusBadRequest, body: `{"error":"invalid_grant"}`}, refresh, googleaccount.ErrSignInExpired},
		"token endpoint down":           {"/token", reply{status: http.StatusBadGateway, body: leakyBody}, refresh, googleaccount.ErrUnreachable},
		"connection cut while renewing": {"/token", reply{isCut: true}, refresh, googleaccount.ErrUnreachable},
		"Drive API off, old reason":     {"/drive/about", reply{status: http.StatusForbidden, body: `{"error":{"errors":[{"reason":"accessNotConfigured"}]}}`}, account, googleaccount.ErrDriveDisabled},
		"Drive API off, new reason":     {"/drive/about", reply{status: http.StatusForbidden, body: `{"error":{"details":[{"reason":"SERVICE_DISABLED"}]}}`}, account, googleaccount.ErrDriveDisabled},
		"Drive refuses the app":         {"/drive/about", reply{status: http.StatusForbidden, body: `{"error":{"errors":[{"reason":"insufficientPermissions"}]}}`}, account, googleaccount.ErrRefused},
		"Drive is busy":                 {"/drive/about", reply{status: http.StatusTooManyRequests, body: `{}`}, account, googleaccount.ErrUnreachable},
		"access token revoked":          {"/drive/about", reply{status: http.StatusUnauthorized, body: `{}`}, account, googleaccount.ErrTokenRejected},
		"Drive down":                    {"/drive/about", reply{status: http.StatusServiceUnavailable, body: leakyBody}, account, googleaccount.ErrUnreachable},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			provider, _ := newTestProvider(t, map[string][]reply{testCase.path: {testCase.reply}})
			err := testCase.call(t.Context(), provider)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("error = %v, want %v", err, testCase.want)
			}
			for _, hidden := range []string{testClientSecret, testRefreshToken, testDeviceCode, testAccessToken} {
				if strings.Contains(err.Error(), hidden) {
					t.Errorf("error leaks %q: %v", hidden, err)
				}
			}
		})
	}
}

func TestAccountReadsUsageAndTreatsAMissingLimitAsUnlimited(t *testing.T) {
	t.Parallel()
	provider, _ := newTestProvider(t, map[string][]reply{"/drive/about": {
		{status: http.StatusOK, body: `{"user":{"emailAddress":"learner@example.com"},"storageQuota":{"limit":"214748364800","usage":"40802189312"}}`},
		{status: http.StatusOK, body: `{"user":{"emailAddress":"learner@example.com"},"storageQuota":{"usage":"40802189312"}}`},
	}})
	limited, err := provider.Account(t.Context(), secret.New(testAccessToken))
	if err != nil || limited.Email != "learner@example.com" || limited.UsedBytes != 40802189312 || limited.QuotaBytes == nil || *limited.QuotaBytes != 214748364800 {
		t.Errorf("Account = %+v, %v", limited, err)
	}
	unlimited, err := provider.Account(t.Context(), secret.New(testAccessToken))
	if err != nil || unlimited.QuotaBytes != nil {
		t.Errorf("Account without a limit = %+v, %v; want no quota", unlimited, err)
	}
}
