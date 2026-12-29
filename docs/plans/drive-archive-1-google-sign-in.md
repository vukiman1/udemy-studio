# Google Sign-in Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Trang Cloud storage có nút Sign in with Google; đăng nhập xong thì hiện email và dung lượng Drive, khởi động lại app vẫn còn đăng nhập.

**Architecture:** `internal/googleaccount` giữ trạng thái đăng nhập và cấp access token cho các bước sau. `internal/adapter/googledrive` nói chuyện với Google bằng device flow có sẵn trong `golang.org/x/oauth2`. Refresh token được niêm phong bằng `sealedbox` trong bảng `settings`, giống khoá R2.

**Tech Stack:** Go 1.27, `golang.org/x/oauth2` v0.37.0 (đang là dependency gián tiếp, chuyển thành trực tiếp), oapi-codegen, SQLite, React 19, TanStack Query.

**Spec:** [drive-archive.md](drive-archive.md), mục 4 và bước 1 của mục 8.

## Global Constraints

- Tách nhánh `feat/google-sign-in` từ `origin/develop`, trong worktree riêng, vì checkout hiện tại có thay đổi chưa commit của `feat/cloud-brand-name`.
- **Không commit, push hay mở PR** cho tới khi An nói "tạo pull". Cuối mỗi task chỉ chạy kiểm tra.
- Không thêm comment vào code. Chữ trên giao diện bằng tiếng Anh, ngắn, không có câu giải thích.
- Quyền duy nhất được xin: `https://www.googleapis.com/auth/drive.file`.
- Client ID và secret chỉ đọc từ `UDEMY_STUDIO_GOOGLE_CLIENT_ID` và `UDEMY_STUDIO_GOOGLE_CLIENT_SECRET`. Không có flag, vì flag lộ trong danh sách tiến trình.
- Token và secret luôn nằm trong `secret.Secret`; không vào log, thông báo lỗi hay API.
- Test chỉ cho hành vi quan trọng. Không test nào gọi Google thật.

## Review Focus

1. Mất mạng vài giây trong lúc chờ nhập mã: vẫn chờ tiếp, không báo hỏng. → Task 2
2. Bấm Cancel đúng lúc Google vừa chấp thuận: không được tự đăng nhập. → Task 1
3. Chưa bật Drive API cho ứng dụng Google: báo đúng nguyên nhân, không báo "mất mạng". → Task 2
4. Google huỷ phiên (đổi quyền, 6 tháng không dùng): hiện nút đăng nhập lại, không lỗi 500. → Task 1
5. Tài khoản không giới hạn dung lượng: Google bỏ trống `limit`, không được hiện "/ 0 GB". → Task 2, Task 4

## File Structure

| File | Nhiệm vụ |
|---|---|
| `internal/googleaccount/googleaccount.go` | Kiểu dữ liệu, lỗi, hai interface `Provider` và `SessionStore` |
| `internal/googleaccount/service.go` | Trạng thái, đăng nhập, đăng xuất, cấp token |
| `internal/adapter/sqlite/google_session_store.go` | Lưu phiên đã niêm phong |
| `internal/adapter/googledrive/provider.go` | Device flow, gia hạn token |
| `internal/adapter/googledrive/about.go` | Email và dung lượng |
| `internal/app/google_account.go` | Ghép các phần |
| `internal/transport/httpapi/google.go` | API |
| `web/src/api/google-queries.ts` | Gọi API |
| `web/src/features/storage-settings/GoogleDriveCard.tsx` | Khung Google Drive |

---

### Task 0: Tạo ứng dụng Google

Chế độ Personal không dùng được: nó chỉ tạo project mới và không có loại client TV. Vì vậy dùng External.

- [x] **Step 1:** Tạo project `udemy-studio` bằng tài khoản Google có Drive sẽ cất khoá, bật Drive API.
- [x] **Step 2:** Cấu hình External, tên `udemy-studio`.
- [x] **Step 3:** Tạo client `udemy-studio`, loại TVs and Limited Input devices.
- [x] **Step 4:** An tự chép client ID và secret vào file `.env` riêng, ngoài repo. Không gửi secret qua chat.
- [x] **Step 5:** Thêm tài khoản của An vào Test users. Khi ứng dụng còn ở Testing, chỉ tài khoản trong danh sách này đăng nhập được, và phải đăng nhập lại sau mỗi 7 ngày.
- [x] **Step 6:** Xin mã thử với client ID, không cần secret. Expected: JSON có `user_code` và `verification_url`.
- [ ] **Step 7, trước khi phát hành:** Bấm **Publish app** để bỏ giới hạn 7 ngày. Nút này chỉ mở khi trang Branding có địa chỉ trang chủ và chính sách riêng tư công khai.

---

### Task 1: Trạng thái đăng nhập và nơi lưu phiên

**Files:**
- Create: `internal/googleaccount/googleaccount.go`, `internal/googleaccount/service.go`, `internal/adapter/sqlite/google_session_store.go`
- Modify: `.golangci.yml` (thêm `**/internal/googleaccount/**` vào `domain-stays-pure`)
- Test: `internal/googleaccount/service_test.go`, `internal/adapter/sqlite/google_session_store_test.go`

**Interfaces — Produces:**

```go
type State string // StateUnavailable "unavailable", StateSignedOut "signed_out", StateWaiting "waiting", StateSignedIn "signed_in", StateExpired "expired"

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
	QuotaBytes *int64 // nil: không giới hạn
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
type Deps struct {
	Provider Provider // nil: server chưa có client ID
	Sessions SessionStore
	Now      func() time.Time
	Logger   *slog.Logger
}

func NewService(deps Deps) *Service
func (service *Service) View(ctx context.Context) (View, error)
func (service *Service) StartSignIn(ctx context.Context) (View, error)
func (service *Service) CancelSignIn()
func (service *Service) SignOut(ctx context.Context) error
func (service *Service) AccessToken(ctx context.Context) (secret.Secret, error)
func (service *Service) Usage(ctx context.Context) (Account, error)
func (service *Service) Run(ctx context.Context) error

func NewGoogleSessionStore(database *sql.DB, box *sealedbox.Box) *GoogleSessionStore // package sqlite
```

Lỗi, dùng đúng chữ này vì giao diện hiện thẳng:

| Tên | Nội dung |
|---|---|
| `ErrUnavailable` | `signing in to Google is not set up on this server` |
| `ErrAlreadySignedIn` | `already signed in to Google; sign out first` |
| `ErrNotSignedIn` | `not signed in to Google` |
| `ErrSignInExpired` | `the sign-in was ended by Google; sign in again` |
| `ErrDenied` | `access was refused on the Google page` |
| `ErrCodeExpired` | `the code expired; sign in again` |
| `ErrDriveNotAllowed` | `access to Drive was not allowed; sign in again and allow it` |
| `ErrClientRejected` | `the client ID or secret was rejected by Google` |
| `ErrDriveDisabled` | `the Google Drive API is not enabled for this Google app` |
| `ErrUnreachable` | `could not reach Google` |
| `ErrUnreadableSession` | `the saved Google sign-in cannot be read` |

**Quy tắc:**
- `StartSignIn` khi đang chờ thì trả lại mã cũ, để bấm hai lần không sinh hai mã. Khi `signed_in` thì trả `ErrAlreadySignedIn`; khi `expired` thì cho đăng nhập lại.
- `Run` là worker chờ chấp thuận, theo mẫu `internal/publish/service.go`: nhận yêu cầu qua channel, mỗi lần đăng nhập có con trỏ riêng. Đóng trang web không làm hỏng lượt đăng nhập.
- Có token thì gọi `Account` lấy email rồi mới lưu phiên. `Account` lỗi thì không lưu, `View` về `signed_out` kèm `Failure`.
- Lưu phiên trong lúc giữ mutex, và chỉ khi lượt đăng nhập đó vẫn là lượt hiện tại.
- `AccessToken` giữ token trong bộ nhớ, gia hạn khi còn dưới 1 phút (`tokenRenewalMargin`). Các lời gọi đồng thời chỉ gia hạn một lần.
- `Refresh` trả `ErrSignInExpired` thì trạng thái thành `expired`, vẫn giữ email.
- `SignOut` chỉ xoá phiên trên máy, **không** gọi revoke. Google ghi rằng revoke huỷ token của mọi client trong project, nên sẽ làm các bản cài khác bị đăng xuất theo.
- Phiên lưu ở setting `google_session`. Không giải mã được thì `Load` trả `ErrUnreadableSession`; service ghi cảnh báo và coi như chưa đăng nhập, như `objectstore.Service.load`.

- [ ] **Step 1: Viết test hỏng.** Provider giả có `approve chan googleaccount.Tokens` để test tự quyết lúc chấp thuận.

```go
func TestApprovalSignsInAndSurvivesARestart(t *testing.T)
// sau StartSignIn: State == StateWaiting, Code.UserCode == "GQVQ-JKEC"
// sau approve: State == StateSignedIn, Email == "learner@example.com"
// NewService mới trên cùng store: State == StateSignedIn

func TestCancellingWhileGoogleApprovesDoesNotSignIn(t *testing.T)
// CancelSignIn rồi mới approve: State == StateSignedOut, store.Load trả found == false

func TestStartingTwiceKeepsTheSameCode(t *testing.T)
// provider.codeRequests == 1

func TestAFailedAccountLookupLeavesNobodySignedIn(t *testing.T)
// provider.accountErr = ErrDriveDisabled: State == StateSignedOut, Failure == ErrDriveDisabled.Error()

func TestTheAccessTokenIsReusedUntilItIsAboutToExpire(t *testing.T)
// hai lần AccessToken: provider.refreshes == 1; đẩy Now tới còn 30s: provider.refreshes == 2

func TestARevokedSignInAsksToSignInAgain(t *testing.T)
// provider.refreshErr = ErrSignInExpired: errors.Is(err, ErrSignInExpired), State == StateExpired, StartSignIn trả nil error

func TestWithoutAGoogleClientSignInIsUnavailable(t *testing.T)
// Provider nil: State == StateUnavailable, StartSignIn trả ErrUnavailable

func TestGoogleSessionIsStoredSealedAndReadsBack(t *testing.T) // package sqlite
// theo TestStorageConfigIsStoredSealedAndReadsBack: dòng thô không chứa refresh token hay email; đọc lại đúng; Delete xong found == false
```

- [ ] **Step 2:** `go test ./internal/googleaccount/ ./internal/adapter/sqlite/` → FAIL vì chưa có package và store.
- [ ] **Step 3:** Viết `googleaccount.go`, `service.go`, `google_session_store.go` theo khối Interfaces và Quy tắc.
- [ ] **Step 4:** `go test -race ./internal/googleaccount/ ./internal/adapter/sqlite/ && go tool golangci-lint run ./internal/...` → PASS, không cảnh báo.

---

### Task 2: Nói chuyện với Google

**Files:**
- Create: `internal/adapter/googledrive/provider.go`, `internal/adapter/googledrive/about.go`
- Modify: `go.mod` (`golang.org/x/oauth2` thành trực tiếp, qua `go mod tidy`)
- Test: `internal/adapter/googledrive/provider_test.go`

**Interfaces:**
- Consumes: `googleaccount.Provider` và các lỗi ở Task 1.
- Produces:

```go
type Client struct {
	ID     string
	Secret secret.Secret
}
type Endpoints struct {
	DeviceCode string
	Token      string
	Drive      string
}

var GoogleEndpoints = Endpoints{
	DeviceCode: "https://oauth2.googleapis.com/device/code",
	Token:      "https://oauth2.googleapis.com/token",
	Drive:      "https://www.googleapis.com/drive/v3",
}

func New(client Client, endpoints Endpoints) *Provider
```

**Quy tắc:**
- Dùng `oauth2.Config` với `AuthStyleInParams`, `DeviceAuth`, `DeviceAccessToken`. Thư viện đã xử lý `verification_url`, `authorization_pending` và `slow_down`.
- Truyền `http.Client` có timeout 30 giây qua `oauth2.HTTPClient`. `DeviceAuth` không gắn context vào request, nên timeout này là giới hạn duy nhất.
- Với `AuthStyleInParams`, thư viện tự gửi `client_secret` khi chờ mã và khi gia hạn; không truyền tay.
- Đọc quyền được cấp bằng `token.Extra("scope")`.
- `DeviceAccessToken` dừng ngay khi mất mạng. `AwaitApproval` gọi lại với cùng mã khi lỗi mạng hoặc HTTP 5xx, tới khi hết `ExpiresAt`.
- Quyền được cấp phải chứa `drive.file`, không thì `ErrDriveNotAllowed`.
- `Account`: `GET {Drive}/about?fields=user(emailAddress),storageQuota(limit,usage)`. Số là chuỗi trong JSON. Thiếu `limit` thì `QuotaBytes == nil`. Thiếu email thì để trống.

| Google trả về | Lỗi |
|---|---|
| `access_denied` | `ErrDenied` |
| hết `ExpiresAt`, `expired_token`, hoặc `invalid_grant` khi chờ mã | `ErrCodeExpired` |
| `invalid_grant` khi gia hạn | `ErrSignInExpired` |
| `invalid_client` | `ErrClientRejected` |
| Drive trả 403 với reason `accessNotConfigured` hoặc `SERVICE_DISABLED` | `ErrDriveDisabled` |
| lỗi mạng, 5xx, mã khác | `ErrUnreachable`, kèm mã lỗi, không kèm body |

- [ ] **Step 1: Viết test hỏng** với `httptest.Server`; `interval` là 1 giây.

```go
func TestSignInWaitsForApprovalThenReturnsTokens(t *testing.T)
// device: 200 {"device_code":"dc","user_code":"GQVQ-JKEC","verification_url":"https://www.google.com/device","expires_in":1800,"interval":1}
// token: lần 1 HTTP 428 {"error":"authorization_pending"}, lần 2 200 kèm refresh_token và scope drive.file
// Code.VerificationURL == "https://www.google.com/device"; Tokens.Refresh.Reveal() == "rt"
// form của lần gọi token có client_id, client_secret, device_code

func TestALostConnectionWhileWaitingDoesNotEndTheSignIn(t *testing.T)
// token: lần 1 ngắt kết nối (Hijack rồi Close), lần 2 HTTP 503, lần 3 200 → AwaitApproval trả nil error

func TestGoogleErrorsAreNamed(t *testing.T)
// bảng: một dòng cho mỗi dòng của bảng lỗi phía trên, cộng thêm scope thiếu drive.file → ErrDriveNotAllowed
// với mọi dòng: err.Error() không chứa client secret, "rt" hay "dc"

func TestAccountReadsUsageAndTreatsAMissingLimitAsUnlimited(t *testing.T)
// {"user":{"emailAddress":"learner@example.com"},"storageQuota":{"limit":"214748364800","usage":"40802189312"}} → *QuotaBytes == 214748364800
// bỏ "limit" → QuotaBytes == nil
```

- [ ] **Step 2:** `go test ./internal/adapter/googledrive/` → FAIL vì chưa có package.
- [ ] **Step 3:** Viết `provider.go` và `about.go`, rồi `go mod tidy`.
- [ ] **Step 4:** `go test -race ./internal/adapter/googledrive/ && go tool golangci-lint run ./internal/... && go mod tidy -diff` → PASS, không có khác biệt.

---

### Task 3: API, cấu hình và ghép vào app

**Files:**
- Create: `internal/app/google_account.go`, `internal/transport/httpapi/google.go`
- Modify: `api/openapi.yaml`, `internal/app/app.go`, `internal/cli/serve.go`, `internal/transport/httpapi/handler.go`, `internal/transport/httpapi/cloud_guard.go`, `compose.yaml`; code sinh ra bằng `task gen`
- Test: `internal/transport/httpapi/google_test.go`, `internal/transport/httpapi/cloud_test.go`, `internal/cli/serve_test.go`

**Interfaces:**
- Consumes: `googleaccount.Service`, `googledrive.New`, `sqlite.NewGoogleSessionStore`.
- Produces: `httpapi.Deps.Google *googleaccount.Service`, `app.Options.Google googledrive.Client`, và API:

| Đường dẫn | operationId | Trả về |
|---|---|---|
| `GET /api/google` | `getGoogleAccount` | 200 `GoogleAccount` |
| `DELETE /api/google` | `signOutOfGoogle` | 204 |
| `POST /api/google/sign-in` | `startGoogleSignIn` | 202 `GoogleAccount`; 409; 502 |
| `DELETE /api/google/sign-in` | `cancelGoogleSignIn` | 204, kể cả khi không có lượt nào đang chờ |
| `GET /api/google/usage` | `getGoogleUsage` | 200 `GoogleUsage`; 204 khi chưa đăng nhập; 409 khi phiên hết hạn; 502 |

```yaml
    GoogleAccount:
      type: object
      required: [state]
      properties:
        state:
          type: string
          enum: [unavailable, signed_out, waiting, signed_in, expired]
        email:
          type: string
        userCode:
          type: string
        verificationUrl:
          type: string
        failure:
          type: string

    GoogleUsage:
      type: object
      required: [usedBytes]
      properties:
        usedBytes:
          type: integer
          format: int64
        quotaBytes:
          type: integer
          format: int64
          description: Left out when the account has no limit
```

**Quy tắc:**
- 409: `ErrUnavailable`, `ErrAlreadySignedIn`, `ErrSignInExpired`. 502: `ErrUnreachable`, `ErrClientRejected`, `ErrDriveDisabled`.
- `serve.go`: `func googleClient(id, clientSecret string) (googledrive.Client, error)`. Cả hai trống thì tính năng tắt. Chỉ có một thì app không khởi động, lỗi `ErrIncompleteGoogleClient` = `set both UDEMY_STUDIO_GOOGLE_CLIENT_ID and UDEMY_STUDIO_GOOGLE_CLIENT_SECRET, or neither`.
- `newGoogleAccount` để `Deps.Provider` là interface nil thật khi thiếu client, không phải con trỏ nil bọc trong interface.
- Vai trò `cloud`: không tạo service, không chạy worker; thêm `/api/google` và `/api/google/` vào `libraryOnlyRoutes`.
- `compose.yaml`: thêm hai biến theo dạng `UDEMY_STUDIO_GOOGLE_CLIENT_ID: ${UDEMY_STUDIO_GOOGLE_CLIENT_ID:-}`. Không sửa `compose.vps.yaml`.

- [ ] **Step 1: Viết test hỏng.**

```go
func TestSigningInToGoogleShowsTheCodeThenTheAccount(t *testing.T)
// POST sign-in: 202, state "waiting", userCode "GQVQ-JKEC", verificationUrl "https://www.google.com/device"
// body không chứa device code; sau approve, GET /api/google: state "signed_in", email "learner@example.com"

func TestUsageOfAnEndedGoogleSignInIsAConflict(t *testing.T)
// provider.refreshErr = ErrSignInExpired: GET /api/google/usage là problem 409, GET /api/google có state "expired"

func TestHalfAGoogleClientIsRefused(t *testing.T) // package cli
// googleClient("id", "") và googleClient("", "secret") trả ErrIncompleteGoogleClient; googleClient("", "") trả nil error
```

Trong `cloud_test.go`, thêm `"/api/google"` vào danh sách đường dẫn của `TestTheCloudCopyRefusesLibraryOnlyRoutesButServesTheCourse`.

- [ ] **Step 2:** `go test ./internal/transport/httpapi/ ./internal/cli/` → FAIL.
- [ ] **Step 3:** Sửa `openapi.yaml`, chạy `task gen`, rồi viết `google.go`, `google_account.go` và phần ghép.
- [ ] **Step 4:** `task lint:go && task test:go` → PASS.

---

### Task 4: Khung Google Drive trên trang Cloud storage

**Files:**
- Create: `web/src/api/google-queries.ts`, `web/src/features/storage-settings/GoogleDriveCard.tsx`
- Modify: `web/src/api/queries.ts` (`googleAccount: ['google-account']`, `googleUsage: ['google-account', 'usage']`), `web/src/api/types.ts`, `web/src/features/storage-settings/StorageSettingsPage.tsx`, `web/src/ui/SettingsCard.tsx`
- Test: `web/src/features/storage-settings/GoogleDriveCard.test.tsx`

**Interfaces:**
- Consumes: API ở Task 3, `StorageUsageMeter`, `Button`, `SettingsCard`.
- Produces:

```ts
export function useGoogleAccount(isEnabled: boolean): UseQueryResult<GoogleAccount>
export function useGoogleUsage(isEnabled: boolean): UseQueryResult<GoogleUsage | null>
export async function startGoogleSignIn(): Promise<GoogleAccount>
export async function cancelGoogleSignIn(): Promise<void>
export async function signOutOfGoogle(): Promise<void>
export function GoogleDriveCard(): ReactElement
```

| Trạng thái | Hiện |
|---|---|
| `unavailable` | `Not set up on this server` |
| `signed_out` | nút **Sign in with Google**, kèm `failure` màu lỗi nếu có |
| `waiting` | mã chữ lớn, nút **Open Google** mở `verificationUrl` ở tab mới (`rel="noreferrer"`), nút **Cancel** |
| `signed_in` | email, thanh dung lượng, nút **Sign out** |
| `expired` | email, `Signed out by Google`, nút **Sign in again** |

**Quy tắc:**
- `useGoogleAccount` hỏi lại mỗi 2 giây khi `waiting`, ngoài ra không hỏi lại.
- Mã dùng class `select-all`, bấm một cái là chọn hết. Không làm nút Copy: trình duyệt khoá clipboard trên trang `http://` không phải localhost, mà app đang mở đúng kiểu đó.
- Không có `quotaBytes` thì chỉ hiện số GB đã dùng, không hiện thanh. Tách `formatGigabytes` khỏi `StorageUsageMeter.tsx` để dùng lại.
- Lỗi khi lấy dung lượng hiện ngay trong khung; nếu là 409 thì tải lại `googleAccount`.
- Chỉ hiện khung khi `useIsLibraryCopy()`.
- `SettingsCard` đang dùng id cố định `settings-card-title`. Đổi sang `useId()`, vì trang này giờ có hai khung.

- [ ] **Step 1: Viết test hỏng**, giả `fetch` như `SavedCourses.test.tsx`.

```tsx
it('shows the code to type after pressing sign in')
// bấm "Sign in with Google" → thấy "GQVQ-JKEC", link "Open Google" có href https://www.google.com/device

it('shows the account and usage once signed in')
// thấy "learner@example.com" và "40.8 / 214.7 GB"

it('shows only the used space when the account has no limit')
// usage {usedBytes: 40802189312} → thấy "40.8 GB", không thấy "/"

it('offers to sign in again when Google ended the session')
// state "expired" → thấy nút "Sign in again"
```

- [ ] **Step 2:** `pnpm --dir web test GoogleDriveCard` → FAIL.
- [ ] **Step 3:** Viết `google-queries.ts`, `GoogleDriveCard.tsx`, sửa các file còn lại.
- [ ] **Step 4:** `task check` → PASS toàn bộ.

---

### Task 5: Thử thật

- [ ] **Step 1:** Chạy app trên máy này với thư mục dữ liệu tạm và một thư viện thử, cổng 8770. Hai biến Google đọc từ một file `.env` do An tự điền; không in giá trị ra.
- [ ] **Step 2:** An đăng nhập thật. Kiểm tra: email đúng, dung lượng khớp với `drive.google.com`.
- [ ] **Step 3:** Khởi động lại app → vẫn đăng nhập, dung lượng vẫn hiện.
- [ ] **Step 4:** Bấm Sign in rồi Cancel; bấm Sign out. Cả hai về lại nút đăng nhập.
- [ ] **Step 5:** Gỡ quyền của app tại `https://myaccount.google.com/connections` rồi tải lại trang → hiện **Sign in again**. Access token cũ có thể còn dùng được một lúc, nên khởi động lại app trước khi kiểm tra.
- [ ] **Step 6:** Chụp màn hình desktop và điện thoại, báo kết quả, chờ "tạo pull".

Đưa lên home server chỉ khi An đồng ý phát hành `develop` → `main`. `compose.yaml` trên đó là bản riêng, nên phải thêm hai biến bằng tay, và kiểm tra không có lượt tải hay nén nào đang chạy trước khi khởi động lại.
