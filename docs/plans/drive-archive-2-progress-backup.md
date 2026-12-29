# Progress Backup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Sau khi đăng nhập Google, tiến độ và ghi chú tự lên Drive; nút Restore gộp một bản sao lưu vào máy mà không làm mất gì mới hơn.

**Architecture:** `internal/learningbackup` giữ định dạng file, cách gộp, và worker sao lưu. `internal/adapter/googledrive` thêm phần tìm, gửi, đọc file, bước 3 dùng lại. Token lấy từ `googleaccount.Service` đã có. SQLite đọc và gộp trong một transaction.

**Tech Stack:** Go 1.27, Drive API v3 qua `net/http`, SQLite + sqlc, oapi-codegen, React 19, TanStack Query. Không thêm dependency.

**Spec:** [drive-archive.md](drive-archive.md), mục 5 "Sao lưu tiến độ và ghi chú", "Restore", và bước 2 của mục 8.

## Global Constraints

- Nhánh `feat/drive-progress-backup` từ `origin/develop`, trong worktree riêng. Chép hai file kế hoạch và thiết kế này sang đó.
- **Không commit, push hay mở PR** cho tới khi An nói "tạo pull".
- Không thêm comment vào code. Chữ trên giao diện bằng tiếng Anh, ngắn, không có câu giải thích.
- Quyền Google giữ nguyên `drive.file`. Token nằm trong `secret.Secret`, không vào log hay thông báo lỗi.
- Sao lưu tối đa 10 phút một lần. Không có thay đổi thì không gọi Google.
- Nội dung ghi chú không vào log.
- Vai trò `cloud` không có tính năng này.
- Test chỉ cho hành vi quan trọng. Không test nào gọi Google thật.

## Review Focus

1. Server được khôi phục từ bản sao lưu cũ, hoặc thư mục dữ liệu bị chép sang máy khác: không được ghi đè bản mới hơn trên Drive. → Task 2
2. File sao lưu hỏng, bị sửa tay, hoặc do bản app mới hơn tạo: từ chối cả file, máy không đổi gì. → Task 1
3. Bản sao lưu dùng khoá bài theo đường dẫn, còn máy đã dùng id Udemy: vẫn gộp vào đúng bài, ghi chú không nhân đôi. → Task 1
4. Đang lưu tiến độ đúng lúc Restore: không lượt nào bị mất. → Task 3
5. Drive đầy: báo đúng nguyên nhân, việc học không bị ảnh hưởng. → Task 4

## File Structure

| File | Nhiệm vụ |
|---|---|
| `internal/learningbackup/snapshot.go` | `Snapshot`, `Encode`, `Decode` |
| `internal/learningbackup/merge.go` | Hàm thuần `Merge` |
| `internal/learningbackup/service.go` | Worker, trạng thái, danh sách, Restore |
| `internal/adapter/sqlite/learning_store.go` | Đọc và gộp trong một transaction |
| `internal/adapter/sqlite/installation_store.go` | Mã bản cài và MD5 lần gửi cuối |
| `internal/adapter/googledrive/files.go` | Tìm, tạo thư mục, gửi, đọc file |
| `internal/adapter/googledrive/backup_vault.go` | Quy ước thư mục và nhãn của bản sao lưu |
| `internal/app/learning_backup.go` | Ghép các phần |
| `internal/transport/httpapi/learning_backup.go` | API |
| `web/src/api/learning-backup-queries.ts` | Gọi API |
| `web/src/features/storage-settings/LearningBackupField.tsx` | Dòng Progress & notes |
| `web/src/features/storage-settings/RestoreBackupDialog.tsx` | Chọn bản để Restore |

---

### Task 1: Định dạng file và cách gộp

**Files:**
- Create: `internal/learningbackup/snapshot.go`, `internal/learningbackup/merge.go`
- Modify: `internal/progress/progress.go`, `internal/notes/notes.go`, `.golangci.yml` (thêm `internal/learningbackup` vào `domain-stays-pure`)
- Test: `internal/learningbackup/snapshot_test.go`, `internal/learningbackup/merge_test.go`

**Interfaces:**
- Produces:

```go
type Snapshot struct {
	Progress []progress.Record
	Notes    []notes.Note
}

func (snapshot Snapshot) IsEmpty() bool
func Encode(snapshot Snapshot) ([]byte, error)
func Decode(raw []byte) (Snapshot, error)

type Changes struct {
	Progress    []progress.Record
	NewNotes    []notes.Note
	EditedNotes []notes.Note // ID là ID trên máy
}

func Merge(local, incoming Snapshot, keyRenames map[string]string) Changes

var (
	ErrUnreadableBackup = errors.New("the backup cannot be read")
	ErrNewerBackup      = errors.New("the backup was made by a newer version of the app")
)
```

- `func (record progress.Record) Validate() error` và `func (note notes.Note) Validate() error` dùng lại đúng luật của `Save` và `Add`.

**File JSON:**

```json
{"schema":1,
 "progress":[{"key":"udemy-lecture:1","positionSeconds":42.5,"durationSeconds":120,"completedAt":"…","updatedAt":"…"}],
 "notes":[{"key":"udemy-lecture:1","atSeconds":75.9,"body":"…","createdAt":"…","updatedAt":"…"}]}
```

- Sắp theo khoá, rồi theo lúc tạo. Cùng dữ liệu phải cho cùng byte, vì MD5 dùng để biết có thay đổi hay không. Vì vậy file không ghi giờ sao lưu; giờ lấy từ Drive.
- `Decode` đọc `schema` trước: lớn hơn 1 là `ErrNewerBackup`. JSON sai, `schema` khác 1, hay một dòng không hợp lệ thì bỏ cả file với `ErrUnreadableBackup`.

**Luật gộp:**
- Đổi khoá của cả hai bên theo `keyRenames` trước khi so, vì máy có thể chưa kịp chuyển khoá sau khi quét lại thư viện.
- Tiến độ: bên có `UpdatedAt` mới hơn thắng, bằng nhau thì giữ bản trên máy. `CompletedAt` lấy của máy, máy chưa có thì lấy của bản sao lưu.
- Ghi chú trùng khoá bài và trùng `CreatedAt` là một. `UpdatedAt` mới hơn thắng. Không có trên máy thì thêm.
- `incoming` có hai dòng cho cùng một bài sau khi đổi khoá thì gộp chúng theo cùng luật.
- `Changes` chỉ chứa dòng thật sự đổi.

- [x] **Step 1: Viết test hỏng.**

```go
func TestEncodingIsStableAndReadsBack(t *testing.T)
// cùng dữ liệu, đảo thứ tự: Encode cho cùng byte; Decode(Encode(x)) == x (ID ghi chú không lưu)

func TestABrokenBackupIsRefusedAsAWhole(t *testing.T)
// bảng: không phải JSON; schema 0; một progress có duration 0; một note rỗng → ErrUnreadableBackup, Snapshot rỗng
// schema 2 → ErrNewerBackup

func TestMergeNeverMovesProgressBack(t *testing.T)
// máy mới hơn: không đổi; bản sao lưu mới hơn: lấy vị trí của nó
// xong ở máy, bản sao lưu mới hơn nhưng chưa xong: vẫn xong; xong ở bản sao lưu cũ: thành xong, vị trí của máy giữ nguyên

func TestMergeKeepsTheLatestEditOfANote(t *testing.T)
// trùng bài + CreatedAt: bản sửa sau thắng theo cả hai chiều; note lạ: vào NewNotes

func TestMergingTwiceChangesNothing(t *testing.T)
// áp Changes vào local rồi Merge lại cùng incoming: Changes rỗng

func TestMergeFollowsLecturesToTheirUdemyKeys(t *testing.T)
// incoming có "c/01/001 A", keyRenames → "udemy-lecture:1", máy đã có note đó dưới khoá mới: không thêm note thứ hai
```

- [x] **Step 2:** `go test ./internal/learningbackup/` → FAIL, chưa có package.
- [x] **Step 3:** Viết `snapshot.go`, `merge.go` và hai hàm `Validate`.
- [x] **Step 4:** `go test ./internal/learningbackup/ ./internal/progress/ ./internal/notes/` → PASS.

---

### Task 2: Worker sao lưu và Restore

**Files:**
- Create: `internal/learningbackup/service.go`, `internal/learningbackup/learningbackuptest/vault.go`, `internal/learningbackup/learningbackuptest/stores.go`
- Modify: `internal/googleaccount/service.go`
- Test: `internal/learningbackup/service_test.go`, `internal/googleaccount/service_test.go`

**Interfaces:**
- Consumes: Task 1; `googleaccount.Service.View`.
- Produces:

```go
type Backup struct {
	ID             string
	InstallationID string
	MD5            string
	ModifiedAt     time.Time
	Lectures       int
	Notes          int
}

type Draft struct {
	InstallationID string
	Content        []byte
	Lectures       int
	Notes          int
}

type Installation struct {
	ID           string
	LastMD5      string
	LastBackupAt *time.Time
	PendingMD5   string // lưu trước khi gửi, để không tách file khi mất câu trả lời của Drive
	ReplacedID   string // mã cũ, khi bản trên Drive không phải do dữ liệu này gửi
}

type Vault interface {
	Find(ctx context.Context, installationID string) (Backup, bool, error)
	List(ctx context.Context) ([]Backup, error)
	Create(ctx context.Context, draft Draft) (Backup, error)
	Update(ctx context.Context, id string, draft Draft) (Backup, error)
	Read(ctx context.Context, id string) ([]byte, error) // ErrBackupNotFound
}

type LearningStore interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	Apply(ctx context.Context, plan func(local Snapshot) Changes) (Changes, error)
}

type InstallationStore interface {
	Load(ctx context.Context, email string) (Installation, bool, error)
	Save(ctx context.Context, email string, installation Installation) error
}

type Deps struct {
	Account       interface{ View(context.Context) (googleaccount.View, error) }
	Vault         Vault
	Learning      LearningStore
	Installations InstallationStore
	KeyRenames    func() map[string]string
	Now           func() time.Time
	Logger        *slog.Logger
}

func (service *Service) Run(ctx context.Context) error
func (service *Service) Status(ctx context.Context) (Status, error) // LastBackupAt *time.Time, Failure string
func (service *Service) Backups(ctx context.Context) ([]ListedBackup, error) // mới nhất trước
func (service *Service) Restore(ctx context.Context, id string) (Restored, error) // Lectures, Notes đã đổi
```

- `ListedBackup` là `Backup` thêm `IsThisInstallation` và `IsSuggested`.
- `googleaccount`: thêm `func (service *Service) WithAccessToken(ctx context.Context, call func(context.Context, secret.Secret) error) error`. Gặp `ErrTokenRejected` thì bỏ token, lấy token mới và gọi lại đúng một lần. `Usage` chuyển sang dùng hàm này.

**Mỗi phút worker làm:**
1. Chưa đăng nhập: xoá lịch và lỗi cũ, dừng. Đổi email cũng coi như lần đầu.
2. Chưa đủ 10 phút từ lần thử trước: dừng. Lần thử là lần có gọi Google; lần hỏng cũng tính, nên lỗi mạng thì thử lại sau 10 phút.
3. Lấy snapshot, tính MD5. Trùng MD5 đã xác nhận trong phiên chạy này: dừng, không gọi Google, trừ khi đã quá một ngày từ lần xác nhận trước. Khác thì `Decode` lại chính nội dung sắp gửi; không đọc được thì báo lỗi ở `Failure` và không gửi, để không bao giờ có bản sao lưu mà Restore từ chối.
4. `Find` file của mã bản cài rồi làm theo bảng:

| Trên Drive | Làm gì |
|---|---|
| Chưa có file, snapshot rỗng | Không gửi |
| Chưa có file, snapshot có dữ liệu | `Create` |
| MD5 trùng `LastMD5` hoặc `PendingMD5` | Nội dung khác thì `Update`, giống thì chỉ ghi nhận |
| MD5 khác cả hai và khác nội dung sắp gửi | Dữ liệu này không phải là bản đã gửi file đó. Sinh mã mới, lưu mã cũ vào `ReplacedID`, `Create` file mới |

5. MD5 Drive trả về phải trùng MD5 tính trên máy, rồi mới lưu `LastMD5`.

- `Lectures` là số bài có tiến độ, `Notes` là số ghi chú.
- Mã bản cài: `rand.Text()`, tạo ở lần gửi đầu.
- Mã bản cài giữ riêng cho từng tài khoản Google, để đổi qua đổi lại tài khoản không bị coi là dữ liệu cũ.
- `IsSuggested`: file của `ReplacedID`; nếu không có và máy chưa có tiến độ lẫn ghi chú thì là file mới nhất.
- `Restore` và lượt sao lưu dùng chung một mutex. Restore xong file của `ReplacedID` thì xoá trường đó.

- [x] **Step 1: Viết test hỏng**, dùng `testing/synctest`.

```go
func TestChangesAreBackedUpAtMostEveryTenMinutes(t *testing.T)
// đăng nhập, có dữ liệu: gửi trong 1 phút đầu; đổi tiếp ở phút 2: tới phút 11 mới gửi; không đổi thêm 1 giờ: không lời gọi Vault nào

func TestANewInstallationWithoutProgressSendsNothing(t *testing.T)

func TestOlderDataNeverOverwritesANewerBackup(t *testing.T)
// LastMD5 của máy khác MD5 trên Drive: file cũ còn nguyên byte, có file thứ hai với mã khác, file cũ IsSuggested

func TestAFailedBackupIsShownAndTriedAgain(t *testing.T)
// Vault trả ErrUnreachable: Status.Failure có lỗi; 10 phút sau thành công: Failure rỗng, LastBackupAt có giá trị

func TestRestoringMergesTheChosenBackup(t *testing.T)
// máy trống: file mới nhất IsSuggested; Restore: dữ liệu có trên máy, trả đúng số bài và ghi chú; Restore lần hai trả 0, 0

func TestAnUnreadableBackupChangesNothing(t *testing.T)
// Read trả JSON hỏng: ErrUnreadableBackup, snapshot trên máy y nguyên
```

Trong `googleaccount`: `TestARejectedTokenIsRenewedOnce` — `call` trả `ErrTokenRejected` lần đầu, nil lần hai: đúng một lần `Refresh`, không lỗi; luôn trả `ErrTokenRejected`: `call` chạy đúng hai lần.

- [x] **Step 2:** `go test ./internal/learningbackup/ ./internal/googleaccount/` → FAIL.
- [x] **Step 3:** Viết `service.go`, các bản giả và `WithAccessToken`.
- [x] **Step 4:** `go test -race ./internal/learningbackup/ ./internal/googleaccount/` → PASS.

---

### Task 3: Lưu trong SQLite

**Files:**
- Create: `internal/adapter/sqlite/learning_store.go`, `internal/adapter/sqlite/installation_store.go`
- Test: `internal/adapter/sqlite/learning_store_test.go`

**Interfaces:**
- Consumes: `learningbackup.LearningStore`, `learningbackup.InstallationStore`, `UpsertProgress`, `CreateNote`.
- Produces: `NewLearningStore(database *sql.DB) *LearningStore`, `NewInstallationStore(database *sql.DB) *InstallationStore`.

- `Snapshot` đọc hai bảng trong một transaction.
- `Apply` đọc, gọi `plan`, ghi, trong một transaction. App chỉ mở một kết nối SQLite, nên lượt lưu tiến độ phải chờ transaction xong. `plan` không được gọi database, nếu không sẽ tự khoá.
- Bản cài lưu dạng JSON ở setting `learning_backup_installation:<email>`. Không có gì bí mật nên không niêm phong.
- Không thêm migration.

- [x] **Step 1: Viết test hỏng.**

```go
func TestApplyWritesProgressAndNotesTogether(t *testing.T)
// Changes có progress, note mới, note sửa: đọc lại đủ cả ba, CreatedAt của note mới giữ nguyên tới nano giây

func TestAFailedApplyLeavesNothingBehind(t *testing.T)
// ctx bị huỷ trong lúc plan chạy: lỗi, cả hai bảng y nguyên

func TestProgressSavedDuringApplyIsKept(t *testing.T)
// goroutine lưu progress khác bài trong lúc plan đang chạy: cả hai đều còn
```

- [x] **Step 2:** `go test ./internal/adapter/sqlite/` → FAIL.
- [x] **Step 3:** Viết hai store, dùng lại query đã có.
- [x] **Step 4:** `go test -race ./internal/adapter/sqlite/` → PASS.

---

### Task 4: Gửi và đọc file trên Drive

**Files:**
- Create: `internal/adapter/googledrive/files.go`, `internal/adapter/googledrive/backup_vault.go`
- Modify: `internal/adapter/googledrive/about.go` (đặt tên `storageQuotaExceeded`), `internal/adapter/googledrive/provider.go` (`Endpoints.Upload`), `internal/googleaccount/googleaccount.go` (`ErrDriveFull` = `Google Drive is full`)
- Test: `internal/adapter/googledrive/backup_vault_test.go`

**Interfaces:**
- Consumes: `googleaccount.Service.WithAccessToken`, `learningbackup.Vault`.
- Produces: `Files` dùng lại ở bước 3, và:

```go
type AccessTokens interface {
	WithAccessToken(ctx context.Context, call func(context.Context, secret.Secret) error) error
}

func NewBackupVault(endpoints Endpoints, access AccessTokens) *BackupVault
```

**Trên Drive:**

| Mục | Tên | `appProperties` |
|---|---|---|
| Thư mục gốc | `Udemy Studio` | `udemyStudio=root` |
| Thư mục sao lưu | `backup` | `udemyStudio=backups` |
| File | `<mã bản cài>.json` | `udemyStudio=backup`, `installation`, `lectures`, `notes` |

- Luôn tìm theo `appProperties` cùng `trashed = false`, không theo tên. Trùng thì lấy thư mục có `createdTime` cũ nhất. Chưa có thì tạo.
- Danh sách: `fields=nextPageToken,files(id,appProperties,md5Checksum,modifiedTime,createdTime)`, đi hết `nextPageToken`.
- Gửi kiểu resumable, một PUT cho cả nội dung: `POST {Upload}/files?uploadType=resumable` để tạo, `PATCH {Upload}/files/{id}?uploadType=resumable` để cập nhật, metadata JSON trong body, rồi `PUT` tới địa chỉ ở header `Location`. Thêm `fields` để nhận MD5 trong câu trả lời.
- Tài liệu Google chỉ nói "dùng PATCH" mà không ghi địa chỉ cập nhật đầy đủ, nên Task 6 phải thử cập nhật thật.
- `Location` phải cùng scheme và host với `Endpoints.Upload`, nếu không thì dừng, không gửi token đi.
- Đọc: `GET {Drive}/files/{id}?alt=media`, tối đa 32 MiB. 404 là `learningbackup.ErrBackupNotFound`.
- Lỗi khác dùng lại `nameDriveError`.

- [x] **Step 1: Viết test hỏng**, dùng một Drive giả trong bộ nhớ.

```go
func TestTheFirstBackupCreatesItsFolders(t *testing.T)
// chưa có gì: tạo root, backups, file; file nằm trong backups, đủ nhãn, MD5 trả về đúng

func TestALaterBackupUpdatesTheSameFile(t *testing.T)
// PATCH đúng id, không tạo thư mục hay file mới

func TestBackupsAreListedAcrossPages(t *testing.T)

func TestAnUploadAddressOnAnotherHostIsRefused(t *testing.T)
// Location trỏ sang host khác: lỗi, host đó không nhận yêu cầu nào

func TestDriveFileErrorsAreNamed(t *testing.T)
// 403 storageQuotaExceeded → ErrDriveFull; 401 → ErrTokenRejected; 404 khi đọc → ErrBackupNotFound; 503 → ErrUnreachable
```

- [x] **Step 2:** `go test ./internal/adapter/googledrive/` → FAIL.
- [x] **Step 3:** Viết `files.go`, `backup_vault.go`.
- [x] **Step 4:** `go test -race ./internal/adapter/googledrive/` → PASS.

---

### Task 5: API và giao diện

**Files:**
- Create: `internal/app/learning_backup.go`, `internal/transport/httpapi/learning_backup.go`, `web/src/api/learning-backup-queries.ts`, `web/src/features/storage-settings/LearningBackupField.tsx`, `web/src/features/storage-settings/RestoreBackupDialog.tsx`
- Modify: `api/openapi.yaml`, `internal/app/app.go`, `internal/transport/httpapi/{handler,google}.go`, `web/src/api/{queries,types}.ts`, `web/src/features/storage-settings/GoogleDriveCard.tsx`; code sinh ra bằng `task gen`
- Test: `internal/transport/httpapi/learning_backup_test.go`, `web/src/features/storage-settings/LearningBackupField.test.tsx`

**Interfaces:**
- Consumes: `learningbackup.Service`, `sqlite.NewLearningStore`, `sqlite.NewInstallationStore`, `googledrive.NewBackupVault`, `Library.KeyRenames`.
- Produces: `httpapi.Deps.LearningBackup *learningbackup.Service`, và API:

| Đường dẫn | operationId | Trả về |
|---|---|---|
| `GET /api/google/backup-status` | `getLearningBackupStatus` | 200 `{lastBackupAt?, failure?}` |
| `GET /api/google/backups` | `listLearningBackups` | 200 `LearningBackup[]`; 409; 502 |
| `POST /api/google/backups/{backupId}/restore` | `restoreLearningBackup` | 200 `{lectures, notes}`; 404; 409; 422; 502 |

- `LearningBackup`: `id`, `modifiedAt`, `lectures`, `notes`, `isThisInstallation`, `isSuggested`.
- 409: chưa đăng nhập, phiên hết hạn, chưa cấu hình. 422: `ErrUnreadableBackup`, `ErrNewerBackup`. 404: `ErrBackupNotFound`.
- Trong `google.go`: thêm `ErrNotSignedIn` vào `isGoogleConflict` và `ErrDriveFull` vào `isGoogleFailure`. `GET /api/google/usage` vẫn trả 204 khi chưa đăng nhập vì nó xét trường hợp đó trước.
- `/api/google/` đã nằm trong `libraryOnlyRoutes`. Không tạo service khi vai trò là `cloud`. Thiếu client Google thì các đường dẫn trả 409.

**Giao diện**, nằm trong khung Google Drive khi đã đăng nhập:

```
Progress & notes · Backed up 14:20                       [ Restore ]

Restore progress & notes
( ) 29 Dec, 14:20 · 312 lectures · 45 notes · This app
(•) 28 Dec, 23:10 · 318 lectures · 47 notes
                                        [ Cancel ]  [ Restore ]
Restored · 6 lectures · 2 notes
```

- Chưa sao lưu lần nào: `Not backed up yet`. Có lỗi thì hiện lỗi dưới dòng đó, vẫn giữ giờ thành công gần nhất.
- Có bản `isSuggested`: nút Restore thành nút chính, thêm chữ `Backup found`, và bản đó được chọn sẵn.
- Không có bản nào: nút Restore tắt.
- `backup-status` hỏi lại mỗi 30 giây khi trang đang mở.
- Restore xong thì `invalidateQueries()` toàn bộ, để thư viện, lịch sử và ghi chú hiện dữ liệu mới.

- [x] **Step 1: Viết test hỏng.**

```go
func TestRestoringABackupBringsBackProgressAndNotes(t *testing.T)
// POST restore: 200 với số đúng; GET /api/courses thấy bài đã xong; GET ghi chú thấy ghi chú

func TestBackupErrorsHaveTheirOwnStatus(t *testing.T)
// chưa đăng nhập 409; id lạ 404; file hỏng 422; mất mạng 502
```

```tsx
it('points at the backup to restore on an empty machine')
// isSuggested: có "Backup found", mở hộp thoại thì bản đó đã được chọn
it('restores the chosen backup and says what changed')
// chọn bản khác, bấm Restore: POST đúng id, hiện "Restored · 6 lectures · 2 notes"
it('keeps the last backup time while showing a failure')
```

- [x] **Step 2:** Chạy test Go và web → FAIL.
- [x] **Step 3:** Sửa `openapi.yaml`, chạy `task gen`, viết phần còn lại.
- [x] **Step 4:** `task lint:go`, `task lint:web`, `task test:go`, `task test:web`, `task build` → PASS, ngoài các lỗi lint có sẵn ở file không đụng tới.

---

### Task 6: Thử thật cùng An

Chạy trên cổng riêng với dữ liệu tạm, không đụng home server. An tự đăng nhập Google.

- [x] **Step 1:** Bản A: học một bài, viết một ghi chú. Trong 1 phút Drive có `Udemy Studio/backup/<mã>.json`.
- [x] **Step 2:** Học tiếp: sau 10 phút cùng file đó được cập nhật, không có file thứ hai.
- [x] **Step 3:** Bản B, dữ liệu trống, cùng tài khoản: thấy `Backup found`, Restore ra đủ bài và ghi chú, Restore lần hai báo 0.
- [x] **Step 4:** Chép thư mục dữ liệu của A trước khi học thêm, học thêm và chờ sao lưu, rồi chạy bản chép cũ: file mới hơn trên Drive còn nguyên, app gợi ý đúng file đó.
- [x] **Step 5:** Tắt mạng rồi bật lại: hiện lỗi, sau đó tự sao lưu.
- [ ] **Step 6:** Đổi tên và chuyển thư mục `Udemy Studio` trên Drive: lượt sau vẫn cập nhật đúng file.
- [ ] **Step 7:** An xoá các file thử trên Drive nếu muốn.

Khi tính năng này lên home server, sửa dòng "being built" ở `kimanlab.online/udemy-studio/` và trang chính sách, rồi chạy `make site-deploy` trong `homeserver-infra`.
