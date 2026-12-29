# Course Upload Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bấm **Drive** trên một khoá, chọn chương, app cất các chương đó lên Google Drive và cho biết chương nào đã cất, chương nào đã đổi.

**Architecture:** `internal/archive` giữ mục lục khoá, cách so sánh, hàng đợi và lượt cất. `internal/adapter/googledrive` thêm gửi file lớn theo khúc và quy ước thư mục, nhãn của khoá. Phần liệt kê file khoá tách khỏi `internal/publish` để cả hai dùng chung.

**Tech Stack:** Go 1.27, Drive API v3 qua `net/http`, SQLite + sqlc, oapi-codegen, React 19, TanStack Query. Không thêm dependency.

**Spec:** [drive-archive.md](drive-archive.md), mục 5 "Cất lên", "Chặn va chạm", và bước 3 của mục 8.

## Global Constraints

- Nhánh `feat/drive-course-upload` từ `origin/develop`, trong worktree riêng. Chép file kế hoạch này sang đó.
- **Không commit, push hay mở PR** cho tới khi An nói "tạo pull".
- Không thêm comment vào code. Chữ trên giao diện bằng tiếng Anh, ngắn, không có câu giải thích.
- **Bước này chỉ đọc thư viện.** Không ghi, đổi tên hay xoá file nào trên máy.
- Trên Drive chỉ dùng thùng rác, không xoá hẳn.
- Quyền Google giữ nguyên `drive.file`. Token nằm trong `secret.Secret`, không vào log hay thông báo lỗi.
- Vai trò `cloud` không có tính năng này.
- Test chỉ cho hành vi quan trọng. Không test nào gọi Google thật.

## Khác với thiết kế

| Thiết kế | Kế hoạch | Lý do |
|---|---|---|
| Ghi `studio.json` sau cùng | Ghi sau mỗi chương | Dừng giữa chừng vẫn giữ được các chương đã xong |
| Tính MD5 lúc gửi | Tính trước khi gửi | Gửi tiếp sau khi rớt mạng không phải tính lại; file đã giống trên Drive thì khỏi gửi |
| Chặn va chạm hai chiều | Chỉ chặn lúc bắt đầu cất. Chiều ngược lại làm ở bước 5 | Cất chỉ đọc file; file đổi giữa chừng bị phát hiện bằng MD5. Bước 5 xoá file nên mới cần khoá thật |
| Không nói | Bấm nhiều khoá thì xếp hàng, như Compress | Cất 100 GB là khoảng 20 khoá |
| Đo rồi mới gửi song song | Gửi 4 file cùng lúc, đo lại ở Task 7 | Khoá AWS có 1.374 file, 1.179 file dưới 5 MB |

Thêm sau khi soát: chương còn file tải dở từ Udemy thì từ chối; mất mạng thì tự thử lại sau 1, 5, 15, 30 và 60 phút; khoá có hai `studio.json` trên Drive thì dừng và báo.

Nút Refresh và việc đọc mọi `studio.json` sau khi đăng nhập làm ở bước 5, cùng mục On Drive. Ở bước này, máy mới đăng nhập chỉ hiện nhãn Drive sau khi mở hộp thoại của khoá đó.

## Review Focus

1. File đổi trong lúc đang gửi, như vừa nén xong: không được ghi là đã cất với nội dung cũ. → Task 4
2. `studio.json` hỏng hoặc do bản app mới hơn tạo: từ chối, không ghi đè. → Task 2
3. Cất thêm vài chương không được làm mất chương khác khỏi `studio.json` hay khỏi Drive. → Task 4
4. Rớt mạng hoặc mất câu trả lời ở khúc cuối: không gửi lại từ đầu, không sinh file trùng. → Task 3
5. File rỗng, tên có dấu nháy đơn hoặc tiếng Việt: gửi được bình thường. → Task 3

## File Structure

| File | Nhiệm vụ |
|---|---|
| `internal/coursefiles/coursefiles.go` | Liệt kê file của khoá, chương của một file, loại nội dung |
| `internal/archive/catalog.go` | `Catalog`: định dạng `studio.json`, `Encode`, `Decode` |
| `internal/archive/plan.go` | Hàm thuần: so máy với Drive, chọn chương |
| `internal/archive/service.go` | Hàng đợi, trạng thái, dừng |
| `internal/archive/upload.go` | Một lượt cất |
| `internal/adapter/googledrive/content.go` | Gửi nội dung theo khúc, gửi tiếp, thử lại |
| `internal/adapter/googledrive/course_vault.go` | Quy ước thư mục và nhãn của khoá |
| `internal/adapter/sqlite/archive_store.go` | Mục lục đã biết và MD5 đã tính |
| `internal/app/archive.go` | Ghép các phần, hỏi khoá có đang bận không |
| `internal/transport/httpapi/archive.go` | API |
| `web/src/api/archive-queries.ts` | Gọi API |
| `web/src/features/archive/` | Hộp thoại Drive |

---

### Task 1: Tách phần liệt kê file khoá

**Files:**
- Create: `internal/coursefiles/coursefiles.go`, `internal/coursefiles/coursefiles_test.go`
- Delete: `internal/publish/course_files.go`
- Modify: `internal/publish/{chapters,changes,service}.go`, `.golangci.yml` (thêm `internal/coursefiles` và `internal/archive` vào `domain-stays-pure`)

**Interfaces:**
- Produces:

```go
type File struct { Path string; SizeBytes int64; ModifiedAt time.Time } // Path tính từ thư mục khoá

func List(files fs.FS, courseDir string) ([]File, error)
func ChapterOf(filePath string) string // "" khi file nằm ngay trong thư mục khoá
func ContentType(name string) string
```

Chỉ chuyển chỗ, không đổi hành vi: vẫn bỏ file ẩn trừ `.course.json`, thư mục ẩn, và file đang tải dở.

- [ ] **Step 1:** Viết `TestUnfinishedAndHiddenFilesAreLeftOut`: `.course.json` có mặt; `.DS_Store`, `a.mp4.part`, `.tmp/x` không có.
- [ ] **Step 2:** Chạy `go test ./internal/coursefiles` → FAIL vì chưa có gói.
- [ ] **Step 3:** Chuyển code, sửa `publish` dùng gói mới.
- [ ] **Step 4:** `go test ./internal/coursefiles ./internal/publish` → PASS, không sửa test nào của `publish`.

---

### Task 2: Mục lục và cách so sánh

**Files:**
- Create: `internal/archive/catalog.go`, `internal/archive/plan.go` và test của từng file

**Interfaces:**
- Consumes: `coursefiles.File`, `coursefiles.ChapterOf`
- Produces:

```go
const CatalogFormat = 1

type Catalog struct {
	Format     int
	ArchivedAt time.Time
	Course     CatalogCourse // ID, Dir, Title
	Files      []CatalogFile // Path, SizeBytes, MD5
}

func (catalog Catalog) Encode() ([]byte, error)
func DecodeCatalog(raw []byte) (Catalog, error) // ErrUnreadableCatalog, ErrNewerCatalog
func (catalog Catalog) WithChapter(chapter string, files []CatalogFile, at time.Time) Catalog
func (catalog Catalog) Verified(stored []StoredFile) Catalog

type StoredFile struct { ID, PathKey string; SizeBytes int64; MD5 string }
func PathKey(filePath string) string // SHA-256 dạng hex, vì nhãn của Drive chỉ chứa 124 byte

type Checksum struct { SizeBytes int64; ModifiedAt time.Time; MD5 string }

type Plan struct {
	Chapters      []ChapterPlan // Dir, Files, SizeBytes, PendingBytes, IsArchived, HasChanges
	SharedBytes   int64
	SharedPending int64
	FreeBytes     *int64        // nil khi Google không báo giới hạn
}

func Compare(local []coursefiles.File, checksums map[string]Checksum, catalog Catalog, stored []StoredFile) Plan
```

Quy tắc:

- `Verified` giữ một chương khi **mọi** file của chương trong mục lục còn trên Drive, đúng dung lượng và MD5. Đây là định nghĩa duy nhất của "đã cất"; bước 5 dùng lại trước khi xoá.
- Bản đã lọc bằng `Verified` chỉ để hiển thị và lưu trong SQLite. **Không bao giờ ghi bản đã lọc lên Drive.**
- File trên máy tính là giống khi có MD5 đã lưu, dung lượng và giờ sửa còn khớp, và MD5 bằng bản trên Drive. Chưa có MD5 thì tính là phải gửi; lúc cất sẽ tính MD5 và bỏ qua nếu trùng.
- `HasChanges` chỉ cho chương đã cất: có file phải gửi, hoặc mục lục có file mà máy không còn.
- `DecodeCatalog` từ chối đường dẫn không qua `fs.ValidPath`, vì bước 4 sẽ ghi file theo các đường dẫn này.

- [ ] **Step 1: Viết test hỏng.**

```go
func TestCatalogThatCannotBeTrustedIsRefused(t *testing.T)
// JSON hỏng, đường dẫn "../x" -> ErrUnreadableCatalog; Format 2 -> ErrNewerCatalog

func TestAddingAChapterKeepsTheOthers(t *testing.T)
// WithChapter("02 B") thay file của 02 B, giữ nguyên 01 A và file chung

func TestChapterMissingAFileOnDriveIsNotArchived(t *testing.T)
// thiếu một file, hoặc sai MD5 một file: chương không còn trong Verified, chương khác vẫn còn

func TestOnlyChangedFilesAreLeftToSend(t *testing.T)
// file giống: 0 byte phải gửi; đổi giờ sửa: phải gửi; file mới trong chương đã cất: HasChanges
```

- [ ] **Step 2:** `go test ./internal/archive` → FAIL.
- [ ] **Step 3:** Viết `catalog.go`, `plan.go`.
- [ ] **Step 4:** Chạy lại → PASS.

---

### Task 3: Gửi file lớn và thư mục khoá trên Drive

**Files:**
- Create: `internal/adapter/googledrive/content.go`, `internal/adapter/googledrive/course_vault.go`, `course_vault_test.go`
- Modify: `internal/adapter/googledrive/files.go`, `backup_vault.go` (dùng chung `*Files` và thư mục gốc), `about.go`, `fake_drive_test.go`, `internal/app/learning_backup.go`

**Interfaces:**
- Consumes: `archive.StoredFile`, `archive.PathKey`
- Produces, khai báo interface ở `internal/archive/service.go`:

```go
type Vault interface {
	Open(ctx context.Context, course CatalogCourse) (Shelf, error)
}

type Shelf interface {
	Files() []StoredFile
	ReadCatalog(ctx context.Context) (raw []byte, found bool, err error)
	WriteCatalog(ctx context.Context, raw []byte) error
	Put(ctx context.Context, upload Upload) (StoredFile, error)
	Trash(ctx context.Context, fileID string) error
}

type Upload struct {
	ReplacesID  string // rỗng thì tạo file mới
	Path        string
	ContentType string
	Content     io.ReaderAt
	SizeBytes   int64
	OnSent      func(delta int64) // âm khi Drive nhận ít hơn số đã gửi
}
```

`googledrive.NewBackupVault(files *Files)` và `googledrive.NewCourseVault(files *Files)` nhận cùng một `*Files`. Hàm tìm hoặc tạo thư mục gốc chuyển sang `Files`, có mutex, để sao lưu và cất khoá không cùng tạo ra hai thư mục gốc.

**Nhãn** (`appProperties`), thư mục và file đều được tìm theo nhãn, không theo tên:

| Mục | `udemyStudio` | Nhãn khác |
|---|---|---|
| Thư mục khoá | `course` | `course=<id khoá>` |
| Thư mục con | `folder` | `course`, `path=<PathKey>` |
| File | `file` | `course`, `path=<PathKey>` |
| `studio.json` | `catalog` | `course` |

- Một lượt tìm `course=<id>` với `pageSize=1000` lấy về tất cả. `Open` không tạo gì; thư mục chỉ tạo khi `Put` cần. Khoá AWS cần hai trang.
- Hai file cùng `path`: giữ file có MD5 trùng mục lục, không có thì giữ file mới nhất. File thừa để yên.

**Gửi theo khúc** 8 MiB, `Content-Range: bytes a-b/tổng`, client riêng có hạn 5 phút cho mỗi khúc:

| Drive trả lời | Việc làm |
|---|---|
| 200, 201 | Xong, đọc file từ câu trả lời |
| 308 | Gửi tiếp từ `Range`; không có `Range` thì từ 0 |
| Mất mạng, 5xx, 429, 403 `rateLimitExceeded` hoặc `userRateLimitExceeded` | Chờ, hỏi `Content-Range: bytes */tổng`, rồi theo 200 hoặc 308 |
| Khác | Dừng với lỗi đã đặt tên |

- Chờ 1, 2, 4, 8, 16, 32 giây cộng ngẫu nhiên dưới 1 giây. Quá sáu lần liền không nhận thêm byte nào thì thôi. Nhận thêm thì đếm lại từ đầu.
- Tìm, tạo thư mục và mở lượt gửi cũng thử lại theo cách này. Tạo thư mục dùng mã lấy trước từ `files.generateIds`; Drive trả 409 nghĩa là lần trước đã tạo được.
- File rỗng: một `PUT` không có nội dung, `Content-Range: bytes */0`.
- `nameDriveError` xếp hai lý do 403 ở trên vào `ErrUnreachable`, như 429 hiện nay.
- `send` hiện coi 308 là lỗi, phải sửa. Phần gửi JSON của bước 2 chuyển sang dùng chung hàm này.

- [ ] **Step 1:** Mở rộng Drive giả: nhận khúc, trả 308, giới hạn số byte nhận, bỏ câu trả lời, trả lỗi theo lượt, `generateIds`, thùng rác.
- [ ] **Step 2: Viết test hỏng.**

```go
func TestLargeFileContinuesFromWhatDriveReceived(t *testing.T)
// 20 MiB, Drive ngắt giữa khúc 2: nội dung đúng, không gửi lại khúc 1, tổng OnSent bằng 20 MiB

func TestLosingTheLastAnswerDoesNotDuplicateTheFile(t *testing.T)
// bỏ câu trả lời của khúc cuối: Put vẫn trả file, Drive có đúng một file

func TestRateLimitIsWaitedOut(t *testing.T)
// 403 userRateLimitExceeded hai lần rồi thôi: Put thành công, thời gian chờ là 1 s rồi 2 s (hàm chờ giả)

func TestEmptyFileIsStored(t *testing.T)

func TestCourseIsFoundAfterItsFolderIsRenamedAndMoved(t *testing.T)
// đổi tên, chuyển thư mục khoá: Open thấy đủ file, Put chương mới vào đúng thư mục đó
// tên khoá "Let's học Go" không làm hỏng câu tìm

func TestBackupAndCourseShareOneRootFolder(t *testing.T)
// hai vault cùng chạy trên Drive trống: đúng một thư mục gốc
```

- [ ] **Step 3:** `go test ./internal/adapter/googledrive` → FAIL.
- [ ] **Step 4:** Viết `content.go`, `course_vault.go`, sửa phần còn lại.
- [ ] **Step 5:** `go test -race ./internal/adapter/googledrive ./internal/learningbackup` → PASS.

---

### Task 4: Hàng đợi và lượt cất

**Files:**
- Create: `internal/archive/service.go`, `internal/archive/upload.go`, `internal/archive/service_test.go`, `internal/archive/archivetest/vault.go`

**Interfaces:**
- Consumes: Task 1, 2, 3
- Produces:

```go
type Store interface {
	Checksums(ctx context.Context, courseID string) (map[string]Checksum, error)
	SaveChecksum(ctx context.Context, courseID, path string, checksum Checksum) error
	Archived(ctx context.Context, email string) ([]Catalog, error)
	SaveArchived(ctx context.Context, email string, catalog Catalog) error
	ForgetArchived(ctx context.Context, email, courseID string) error
}

type Account interface {
	View(ctx context.Context) (googleaccount.View, error)
	Usage(ctx context.Context) (googleaccount.Account, error)
}

type Deps struct {
	Catalog  *library.Catalog
	Files    fs.FS
	Vault    Vault
	Store    Store
	Account  Account
	BusyWith func(courseID string) string // "" khi rảnh, không thì "being compressed", "being downloaded"…
	Now      func() time.Time
	Logger   *slog.Logger
}

func (service *Service) Plan(ctx context.Context, courseID string) (Plan, error)
func (service *Service) Start(ctx context.Context, courseID string, chapters []string) (Run, error)
func (service *Service) Cancel(courseID string) error
func (service *Service) Runs() []Run
func (service *Service) Archived(ctx context.Context) ([]Summary, error) // CourseID, ArchivedChapters, TotalChapters, HasChanges
func (service *Service) Run(ctx context.Context) error
```

`Run` có `CourseID, State, TotalFiles, SentFiles, SkippedFiles, TotalBytes, SentBytes, CurrentFile, Failure`. `State`: `queued`, `running`, `done`, `failed`, `cancelled`. Hàng đợi theo cách của `transcode.Service`: một khoá một lúc, theo thứ tự bấm.

`Start` trả lỗi: `ErrCourseNotFound`, `ErrNoChapters`, `ErrUnknownChapter`, `ErrAlreadyQueued`, `ErrCourseBusy`, `googleaccount.ErrDriveFull` khi phần phải gửi lớn hơn chỗ trống.

**Một lượt cất:**

1. Đọc lại Drive và `studio.json`. Không đọc được mục lục thì dừng, chưa gửi gì.
2. Gửi nhóm file chung, rồi từng chương đã chọn. Trong mỗi nhóm gửi tối đa 4 file cùng lúc (`errgroup.SetLimit`).
3. Với từng file: lấy MD5 đã lưu nếu dung lượng và giờ sửa còn khớp, không thì tính và lưu. Trùng bản trên Drive thì bỏ qua. Không thì gửi, thay file cũ nếu đã có.
4. MD5 Drive trả về khác MD5 đã tính: tính lại và gửi lại một lần. Vẫn khác thì dừng với `ErrFileChanged` kèm tên file.
5. Xong một chương thì ghi `studio.json` bằng `WithChapter` trên **mục lục đầy đủ** vừa đọc, rồi lưu bản `Verified` vào SQLite.
6. Sau đó mới đưa vào thùng rác bản tên cũ của những file đã đổi tên trong chính chương đó, nhận ra nhờ trùng MD5. File máy không còn thì giữ trên Drive và trong mục lục, vì đó có thể là bản duy nhất. File lạ khác trên Drive thì để yên.

Trước mỗi nhóm, email Google khác lúc bắt đầu thì lượt dừng với lỗi, để một khoá không bị chia ra hai tài khoản.

Bấm dừng: các file đang gửi dừng ngay, chương đã xong vẫn tính là đã cất.

`Plan` cũng lưu kết quả `Verified` vào SQLite, nên nhãn trên thư viện tự đúng lại sau khi mở hộp thoại. Drive không còn gì của khoá thì `ForgetArchived`.

- [ ] **Step 1: Viết test hỏng**, với Vault giả trong bộ nhớ và thư viện là `fstest.MapFS`.

```go
func TestSecondRunSendsOnlyWhatChanged(t *testing.T)
// cất hết; đổi một video; cất lại: SentFiles 1, còn lại Skipped, không có file trùng

func TestStoppedRunKeepsFinishedChapters(t *testing.T)
// dừng ở chương 2: mục lục có chương 1, không có chương 2; bấm lại chỉ gửi phần còn thiếu

func TestFileChangedWhileSendingIsSentAgain(t *testing.T)
// file đổi sau khi tính MD5: mục lục ghi MD5 mới; file đổi mãi: ErrFileChanged, chương không vào mục lục

func TestArchivingOneChapterLeavesTheOthersAlone(t *testing.T)
// Drive có 01 A mà máy không còn; cất 02 B: 01 A còn trong mục lục, không file nào của 01 A vào thùng rác

func TestRenamedFileReplacesTheOldOne(t *testing.T)
// đổi tên bài trong chương đã cất: bản cũ vào thùng rác sau khi mục lục mới đã ghi

func TestUnreadableCatalogStopsBeforeAnythingIsSent(t *testing.T)

func TestBusyCourseAndFullDriveAreRefused(t *testing.T)

func TestSwitchingAccountsStopsTheRun(t *testing.T)

func TestCoursesWaitTheirTurn(t *testing.T)
// hai khoá: khoá sau queued; huỷ khi còn chờ thì không gửi gì
```

- [ ] **Step 2:** `go test ./internal/archive` → FAIL.
- [ ] **Step 3:** Viết `service.go`, `upload.go`.
- [ ] **Step 4:** `go test -race ./internal/archive` → PASS.

---

### Task 5: Lưu trạng thái và ghép vào app

**Files:**
- Create: `internal/adapter/sqlite/migrations/00009_create_archive.sql`, `queries/archive.sql`, `archive_store.go`, `archive_store_test.go`, `internal/app/archive.go`
- Modify: `internal/app/app.go`

**Interfaces:**
- Produces: `sqlite.NewArchiveStore(database)` thoả `archive.Store`

```sql
CREATE TABLE archived_courses (
    account_email TEXT NOT NULL,
    course_id     TEXT NOT NULL,
    catalog       TEXT NOT NULL,
    PRIMARY KEY (account_email, course_id)
) STRICT;

CREATE TABLE file_checksums (
    course_id   TEXT NOT NULL,
    path        TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    modified_ns INTEGER NOT NULL,
    md5         TEXT NOT NULL,
    PRIMARY KEY (course_id, path)
) STRICT;
```

`BusyWith` trong `internal/app/archive.go` hỏi theo thứ tự: có lượt tải Udemy nào đang chờ hoặc đang chạy (chặn mọi khoá), khoá đang nén, đang dịch, đang đẩy lên R2. `compression` có thể là `nil`.

- [ ] **Step 1:** Viết `TestArchiveStateIsKeptPerAccount`: lưu với tài khoản A, tài khoản B không thấy; MD5 đọc lại giữ đúng giờ sửa tới nano giây.
- [ ] **Step 2:** `go test ./internal/adapter/sqlite` → FAIL.
- [ ] **Step 3:** Viết migration, query, chạy `task gen`, viết store và phần ghép. Chỉ tạo service khi vai trò khác `cloud`; thêm `archive.Run` vào danh sách worker.
- [ ] **Step 4:** `go test ./internal/adapter/sqlite ./internal/app` → PASS.

---

### Task 6: API và giao diện

**Files:**
- Create: `internal/transport/httpapi/archive.go`, `archive_test.go`, `web/src/api/archive-queries.ts`, `web/src/features/archive/{ArchiveDialog,ArchivePlanForm,ArchiveProgress}.tsx`, `archive-selection.ts`, `ArchiveDialog.test.tsx`, `web/src/features/library/use-course-archiving.ts`
- Modify: `api/openapi.yaml`, `httpapi/handler.go`, `cloud_guard.go`, `web/src/api/{queries,types}.ts`, `web/src/features/library/{CourseCard,LibraryPage}.tsx`, `tool-state.ts`

**API:**

| Đường dẫn | Trả về |
|---|---|
| `GET /api/courses/{courseId}/archive/plan` | 200, 404, 409, 422, 502 |
| `POST /api/courses/{courseId}/archive` với `chapters` | 202, 400, 404, 409, 422, 502 |
| `DELETE /api/courses/{courseId}/archive` | 204, 409 |
| `GET /api/archive` | 200: khoá đã cất, số chương, có đổi hay không. Không gọi Google; chưa đăng nhập thì rỗng |
| `GET /api/archive/runs` | 200: các lượt đang chờ, đang chạy, đã xong |

409: chưa đăng nhập, khoá đang bận, đã xếp hàng, Drive đầy. 422: mục lục trên Drive không đọc được. Cả năm đường dẫn vào `libraryOnlyRoutes`.

**Giao diện:**

```
12 / 80 lectures · 6.2 GB   (Drive 15/23)
[Continue] [Translate] [Compress] [Publish] [Drive]

Drive: Backend Fundamentals
  Chapters 8/23     To send 2.1 GB     Free 162 GB
  [x] 01 Introduction              120 MB
  [ ] 02 Protocols          (Drive) 480 MB
  [x] 03 HTTP       (Drive) Changed  12 MB
                          [Cancel]  [Send to Drive]
```

- Nút chỉ hiện khi đã đăng nhập Google. Nhãn nút: `Drive`, `Update Drive` khi có chương đã cất bị đổi, `Queued`, `Drive 42%`.
- Nhãn trên thẻ: `Drive` khi đã cất đủ, `Drive 15/23` khi mới một phần.
- Chọn sẵn các chương chưa cất hoặc đã đổi. Không còn gì phải gửi thì nút tắt và ghi `Up to date`.
- `To send` lớn hơn `Free`: nút tắt, số `Free` màu đỏ.
- Đang chạy: tiến độ, `Stop`, `Run in background`. Lỗi hiện nguyên câu trong hộp thoại, nút trên thẻ chuyển đỏ.
- `runs` hỏi lại mỗi 2 giây khi có lượt đang chờ hoặc đang chạy. Lượt nào kết thúc thì tải lại `GET /api/archive`.

- [ ] **Step 1: Viết test hỏng.**

```go
func TestArchivingACourseShowsItOnDrive(t *testing.T)
// POST 202; runs tới done; GET /api/archive có đúng số chương

func TestArchiveErrorsHaveTheirOwnStatus(t *testing.T)
// chưa đăng nhập 409; khoá đang bận 409; khoá lạ 404; chương lạ 400; mục lục hỏng 422; mất mạng 502
```

```tsx
it('starts with the chapters that are missing or changed on Drive')
it('cannot send more than the free space on Drive')
it('says up to date when nothing is left to send')
```

- [ ] **Step 2:** Chạy test Go và web → FAIL.
- [ ] **Step 3:** Sửa `openapi.yaml`, chạy `task gen`, viết phần còn lại.
- [ ] **Step 4:** Xem thẻ khoá ở 1200 px và 375 px: năm nút không tràn, không đè nhau.
- [ ] **Step 5:** `task lint:go`, `task lint:web`, `task test:go`, `task test:web`, `task build` → PASS, ngoài các lỗi lint có sẵn ở file không đụng tới.
- [ ] **Step 6:** Sửa `drive-archive.md` theo bảng "Khác với thiết kế".

---

### Task 7: Thử thật cùng An

Chạy trên cổng riêng với bản chép của một khoá thật, không đụng home server và thư viện thật. An tự đăng nhập Google.

- [ ] **Step 1:** Cất một chương của khoá AWS. Trên Drive thấy `Udemy Studio/<khoá>/<chương>/<file>`, mở xem được video ngay trên Drive. Thêm một file rỗng vào chương thử, vì tài liệu Google không nói rõ trường hợp này.
- [ ] **Step 2:** Đo thời gian của một chương nhiều file nhỏ với 1 và 4 file cùng lúc. Giữ số nhanh hơn, ghi kết quả vào đây. Kết quả 2026-12-29: gửi 1 file mỗi lần mất 3,0 giây một file, 4 file cùng lúc mất 0,75 giây một file, nên giữ 4.
- [ ] **Step 3:** Cất nhiều chương, dừng giữa chừng, khởi động lại app, bấm lại: file đã xong không gửi lại, Drive không có file trùng.
- [ ] **Step 4:** Ngắt mạng của app qua proxy giữa một video lớn rồi mở lại: gửi tiếp, MD5 đúng.
- [ ] **Step 5:** Thay một video bằng bản đã nén: nút thành `Update Drive`, chỉ gửi video đó.
- [ ] **Step 6:** An đổi tên và chuyển thư mục `Udemy Studio` trên Drive: app vẫn nhận ra khoá, lượt sao lưu tiến độ sau đó vẫn vào đúng file.
- [ ] **Step 7:** An đưa một file vào thùng rác Drive: mở hộp thoại thấy chương đó không còn là đã cất, bấm gửi thì đủ lại.
- [ ] **Step 8:** So danh sách, dung lượng và MD5 của thư mục khoá trên máy trước và sau: không đổi.
- [ ] **Step 9:** An xoá dữ liệu thử trên Drive.

Sau bước này chưa nên xoá khoá nào trên máy: đường tải về là bước 4.
