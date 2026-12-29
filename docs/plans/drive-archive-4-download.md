# Course Download From Drive Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Trong hộp thoại Drive của một khoá, chọn các chương máy không có, app tải về đúng chỗ cũ và chương nào xong thì học được ngay chương đó.

**Architecture:** `internal/archive` thêm lượt tải, dùng chung danh sách lượt chạy với phần cất nhưng có hàng riêng. Mỗi chương tải vào thư mục ẩn trong thư mục khoá, kiểm tra đủ và đúng MD5 rồi mới đổi sang tên thật. `internal/adapter/googledrive` thêm đọc file theo khúc.

**Tech Stack:** Go 1.27, Drive API v3 qua `net/http`, `os.Root`, oapi-codegen, React 19, TanStack Query. Không thêm dependency, không thêm bảng SQLite.

**Spec:** [drive-archive.md](drive-archive.md), mục 5 "Tải về" và bước 4 của mục 8. Bước 3 đã vào `develop` ở PR #91.

## Global Constraints

- Nhánh `feat/drive-course-download` từ `origin/develop`, trong worktree riêng. Chép file kế hoạch này sang đó.
- **Không commit, push hay mở PR** cho tới khi An nói "tạo pull".
- Không thêm comment vào code. Chữ trên giao diện bằng tiếng Anh, ngắn, không có câu giải thích.
- **Không bao giờ ghi đè, đổi tên hay xoá file có sẵn trong thư viện.** App chỉ được xoá trong thư mục ẩn `.from-drive` do chính nó tạo.
- **Bước này không thay đổi gì trên Drive.**
- Quyền Google giữ nguyên `drive.file`. Token nằm trong `secret.Secret`, không vào log hay thông báo lỗi.
- Vai trò `cloud` không có tính năng này.
- Test chỉ cho hành vi quan trọng. Không test nào gọi Google thật.

## Khác với thiết kế

| Thiết kế | Kế hoạch | Lý do |
|---|---|---|
| File gốc đã có thì không ghi đè | Chỉ tải chương mà máy **không có thư mục**. Chương có sẵn thì không đụng tới, kể cả khi thiếu vài file | Không có đường nào làm hỏng file đang có. Bước 5 cũng xoá theo cả chương. Muốn lấy lại một file lẻ thì tải tay trên Drive |
| Mục On Drive có nút Download | Mục đó vẫn ở bước 5. Bước này tải qua hộp thoại của khoá còn ít nhất một chương trên máy; API đã nhận cả khoá không còn trên máy | Đúng thứ tự đã duyệt; bước 5 chỉ còn phải làm giao diện |
| Mỗi lúc một khoá | Một khoá đang cất và một khoá đang tải có thể chạy cùng lúc | Muốn học ngay thì không phải chờ lượt cất 100 GB xong |
| Không nói | Chương thiếu file trên Drive thì hiện nhưng không tải được, ghi `2 missing` | Tải về một chương thiếu bài mà không báo là sai. File trong thùng rác Drive còn khôi phục được 30 ngày |

## Review Focus

1. Mục lục trên Drive bị sửa để trỏ ra ngoài khoá, như `../x`, `.from-drive/x`, hoặc tên thư mục khoá lạ: từ chối, không ghi gì. → Task 2
2. Thư mục chương xuất hiện trong lúc đang tải, như do một lượt tải từ Udemy: giữ nguyên thư mục đó, lượt tải báo lỗi. → Task 3
3. Hết ổ đĩa giữa chừng: báo lỗi, chương dở không hiện trong thư viện. → Task 3
4. Hai file chỉ khác chữ hoa chữ thường, cất từ Linux rồi tải về Mac: báo lỗi, không để mất im lặng một file. → Task 3
5. File bị Google đánh dấu độc hại: lỗi nêu tên file, các chương khác đã xong vẫn dùng được. → Task 1

## File Structure

| File | Nhiệm vụ |
|---|---|
| `internal/adapter/googledrive/fetch.go` | Đọc nội dung file theo khúc, thử lại từng khúc |
| `internal/archive/download_plan.go` | Hàm thuần: chương nào tải được, chọn chương |
| `internal/archive/download.go` | Một lượt tải |
| `internal/archive/staging.go` | Thư mục ẩn của một chương: ghi, kiểm tra, đưa vào chỗ thật |
| `internal/archive/service.go` | Thêm hướng tải, hai hàng chạy song song |
| `internal/platform/diskspace/` | Dung lượng trống của ổ chứa thư viện |
| `web/src/features/archive/DownloadPlanForm.tsx` | Phần chọn chương để tải |

---

### Task 1: Đọc file từ Drive theo khúc

**Files:**
- Create: `internal/adapter/googledrive/fetch.go`
- Modify: `course_vault.go`, `about.go` (`nameDriveError`), `fake_drive_test.go`, `course_vault_test.go`, `internal/archive/vault.go`, `internal/archive/archivetest/vault.go`

**Interfaces:**
- Produces, trong `internal/archive/vault.go`:

```go
Get(ctx context.Context, download Download) error // thêm vào interface Shelf

type Download struct {
	FileID     string
	SizeBytes  int64
	Into       io.Writer            // nhận byte đúng thứ tự, không lặp lại
	OnReceived func(delta int64)
}

var (
	ErrGoneFromDrive  = errors.New("a file is no longer on Drive")
	ErrFlaggedByDrive = errors.New("Google marks a file as harmful; download it by hand on Drive")
)
```

- `GET /files/{id}?alt=media` với `Range: bytes=a-b`, mỗi khúc 8 MiB, hạn 5 phút. Dùng lại `Files.do` và `Files.retry`; chỉ ghi ra `Into` khi đã nhận trọn khúc, nên thử lại không ghi trùng.
- Nhận 206 đúng số byte đã xin, hoặc 200 khi file gọn trong một khúc. Khác thế thì lỗi `errDownloadAnswer`.
- File rỗng: không gọi Google.
- 404 → `ErrGoneFromDrive`. 403 `cannotDownloadAbusiveFile` → `ErrFlaggedByDrive`. Tài liệu Google yêu cầu hỏi người dùng trước khi bỏ qua cảnh báo, nên app không gửi `acknowledgeAbuse`. Tên lý do này không có trong các trang đã đọc, nên lý do lạ vẫn phải hiện nguyên văn.

- [ ] **Step 1: Viết test hỏng.** Drive giả thêm phục vụ `Range` và trả lỗi theo lượt.

```go
func TestLargeFileIsReadInChunksAndSurvivesADrop(t *testing.T)
// 20 MiB, rớt mạng ở khúc 2: nội dung đúng từng byte, khúc 1 chỉ xin một lần, tổng OnReceived bằng 20 MiB

func TestFileThatCannotBeReadIsNamed(t *testing.T)
// 404 -> ErrGoneFromDrive; 403 cannotDownloadAbusiveFile -> ErrFlaggedByDrive; cả hai không thử lại
```

- [ ] **Step 2:** `go test ./internal/adapter/googledrive` → FAIL.
- [ ] **Step 3:** Viết `fetch.go`, sửa phần còn lại.
- [ ] **Step 4:** `go test -race ./internal/adapter/googledrive` → PASS.

---

### Task 2: Chương nào tải được

**Files:**
- Create: `internal/archive/download_plan.go`, `download_plan_test.go`
- Modify: `internal/archive/catalog.go`, `catalog_test.go`, `internal/library/identity.go`, `scanner.go`

**Interfaces:**
- Consumes: `Catalog.Verified`, `Catalog.locate`, `coursefiles.ChapterOf`
- Produces:

```go
func CourseID(courseDir string) string // internal/library, scanner.go dùng lại

type DownloadChapter struct {
	Dir          string
	Files        int
	SizeBytes    int64
	MissingFiles int // không còn trên Drive hoặc khác mục lục; lớn hơn 0 thì không tải được
}

func Downloadable(catalog Catalog, stored []StoredFile, isHere func(chapter string) bool) []DownloadChapter
func SelectDownloads(offered []DownloadChapter, chapters []string) (totalBytes int64, err error)
// ErrNoChapters, ErrUnknownChapter, ErrIncompleteOnDrive

func (catalog Catalog) checkCourse(courseID string) error // ErrUnreadableCatalog
```

- `Plan` thêm `Downloads []DownloadChapter` và `LocalFreeBytes int64`.
- "Có trên máy" nghĩa là thư mục chương tồn tại và không rỗng, kể cả khi chỉ còn file ẩn.
- `DecodeCatalog` từ chối thêm chương có tên bắt đầu bằng dấu chấm.
- `checkCourse`: `Course.Dir` là một tên thư mục đơn, không bắt đầu bằng dấu chấm, và `library.CourseID(Course.Dir)` bằng mã khoá đang hỏi. Chỉ cần khi khoá không có trên máy, vì khi đó tên thư mục lấy từ Drive.

- [ ] **Step 1: Viết test hỏng.**

```go
func TestOnlyWholeChaptersMissingHereAreOffered(t *testing.T)
// chương có trên máy: không hiện; chương thiếu một file trên Drive: MissingFiles 1, chọn thì ErrIncompleteOnDrive

func TestCatalogCannotPointOutsideItsCourse(t *testing.T)
// "../x", ".from-drive/x", Dir "a/b", Dir của khoá khác -> ErrUnreadableCatalog
```

- [ ] **Step 2:** `go test ./internal/archive ./internal/library` → FAIL.
- [ ] **Step 3:** Viết code.
- [ ] **Step 4:** Chạy lại → PASS, không đổi mã khoá nào trong test có sẵn của `library`.

---

### Task 3: Lượt tải

**Files:**
- Create: `internal/archive/download.go`, `staging.go`, `download_test.go`
- Modify: `internal/archive/service.go`, `upload.go`, `archivetest/`

**Interfaces:**
- Consumes: Task 1, 2
- Produces:

```go
type Direction string // DirectionUpload "upload", DirectionDownload "download"; thêm vào Run

type Local interface { // *os.Root thoả
	Stat(name string) (fs.FileInfo, error)
	MkdirAll(name string, perm fs.FileMode) error
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	Rename(oldName, newName string) error
	RemoveAll(name string) error
}

// thêm vào Deps
Local          Local
LocalFreeBytes func() (int64, error)
AfterChapter   func(ctx context.Context) error
AfterDownload  func(ctx context.Context) error

func (service *Service) StartDownload(ctx context.Context, courseID string, chapters []string) (Run, error)

var (
	ErrIncompleteOnDrive = errors.New("the chapter is not complete on Drive")
	ErrLocalDiskFull     = errors.New("not enough free space on this machine")
	ErrChapterAppeared   = errors.New("the chapter is already on this machine")
	ErrDamagedDownload   = errors.New("a file from Drive differs from what was sent")
)
```

**Hàng chạy:** `Run` mở hai vòng lặp, một cho mỗi hướng; mỗi vòng có kênh `wake` riêng và lấy lượt đầu tiên của hướng mình. Một khoá vẫn chỉ có một lượt đang chờ hoặc đang chạy, ở hướng nào cũng vậy. `Cancel`, `Runs`, chờ khi mất mạng dùng chung cho cả hai hướng.

`Plan` nhận cả khoá không còn trên máy: `Chapters` rỗng, `Downloads` đầy đủ. Không có cả trên máy lẫn trên Drive thì `ErrCourseNotFound`.

`StartDownload` từ chối khi khoá đang bận (dùng `BusyWith` như lúc cất), chương không tải được, hoặc ổ đĩa không đủ. Luôn chừa lại 1 GiB trống cho cơ sở dữ liệu và hệ thống; `LocalFreeBytes` trong `Plan` đã trừ phần này.

**Một lượt tải:**

1. Đọc lại Drive và `studio.json`, tính lại danh sách chương tải được và chỗ trống.
2. File chung như `.course.json`, `cover.jpg`: tải file nào máy chưa có, trước mọi chương, để bài học nhận đúng mã Udemy và tiến độ cũ. File đã có thì để nguyên.
3. Với từng chương: hỏi lại tài khoản Google và `BusyWith`, rồi tải vào `<khoá>/.from-drive/<chương>/`, tối đa 4 file cùng lúc.
4. Mỗi file: đã nằm trong thư mục ẩn, đúng dung lượng và MD5 thì bỏ qua. Không thì tải từ đầu, tính MD5 trong lúc ghi, `Sync` rồi đóng. Sai MD5 thì tải lại một lần, vẫn sai thì `ErrDamagedDownload` kèm tên file.
5. Đủ các file: đếm lại thư mục ẩn, số file và dung lượng phải khớp mục lục. Bước này bắt được hai tên chỉ khác chữ hoa.
6. Thư mục chương thật đã có thì `ErrChapterAppeared`. Chưa có thì `Rename` thư mục ẩn sang tên thật.
7. Lưu MD5 và giờ sửa của từng file vào `file_checksums`, để chương vừa tải không bị coi là đã đổi. Rồi gọi `AfterChapter`.
8. Hết lượt, kể cả lỗi hoặc bị dừng sau khi đã xong ít nhất một chương: gọi `AfterDownload` một lần. Xong hết thì xoá `.from-drive`.

Mất mạng lâu thì tự thử lại như lúc cất. Lượt chạy nhớ các chương nó đã xong; lần thử sau chỉ làm phần còn lại, không coi chương đã xong là chương lạ.

Dừng hoặc lỗi giữa chừng thì giữ các file đã tải xong trong `.from-drive`, tối đa một chương mỗi khoá, để lần sau tải tiếp. Bộ quét thư viện và phần cất đều bỏ qua thư mục ẩn này.

File mới có quyền `0644`, thư mục `0755`, như file tải từ Udemy.

- [ ] **Step 1: Viết test hỏng**, thư viện là `os.OpenRoot(t.TempDir())`, Drive là `archivetest.Vault`.

```go
func TestDownloadedChapterIsTheSameAsTheOneSent(t *testing.T)
// cất hai chương, xoá một chương, tải về: giống từng byte; Plan sau đó báo đã cất, không có gì phải gửi

func TestChapterStaysHiddenUntilItIsComplete(t *testing.T)
// dừng giữa chương 2: chương 1 có trong thư viện, chương 2 không; tải lại chỉ lấy file còn thiếu

func TestFilesAlreadyHereAreNeverReplaced(t *testing.T)
// .course.json trên máy khác bản trên Drive: giữ bản trên máy
// thư mục chương xuất hiện lúc đang tải: ErrChapterAppeared, nội dung của nó không đổi

func TestDamagedFileNeverReachesTheLibrary(t *testing.T)
// Drive trả sai nội dung một lần: tải lại và xong; sai mãi: ErrDamagedDownload, không có thư mục chương

func TestFullDiskLeavesNoHalfChapter(t *testing.T)
// Local trả ENOSPC ở file thứ hai: lượt failed, không có thư mục chương, file thứ nhất còn để tải tiếp

func TestOutageBetweenChaptersIsWaitedOut(t *testing.T)
// mất mạng sau chương 1: lần thử sau chỉ tải chương 2, lượt kết thúc done

func TestNamesThatCollideOnThisDiskStopTheChapter(t *testing.T)
// "001 A.pdf" và "001 a.pdf" trên ổ không phân biệt hoa thường: lỗi; bỏ qua test nếu ổ có phân biệt

func TestCourseGoneFromThisMachineComesBack(t *testing.T)
// thư mục khoá không còn: tải về tạo lại đúng tên, .course.json có trước chương đầu tiên, mã khoá như cũ

func TestDownloadIsRefusedWhenItCannotSucceed(t *testing.T)
// ổ đĩa thiếu chỗ, khoá đang bận, chương đã có trên máy, khoá đang được cất

func TestDownloadDoesNotWaitForAnUploadOfAnotherCourse(t *testing.T)
```

- [ ] **Step 2:** `go test ./internal/archive` → FAIL.
- [ ] **Step 3:** Viết `staging.go`, `download.go`, sửa `service.go`.
- [ ] **Step 4:** `go test -race ./internal/archive` → PASS, không sửa ý nghĩa test nào của bước 3.

---

### Task 4: Ghép vào app

**Files:**
- Create: `internal/platform/diskspace/{free_unix,free_other}.go`
- Modify: `internal/app/{app,archive}.go`, `internal/app/library_refresh.go` nếu cần

**Interfaces:**
- Produces: `func Free(dir string) (int64, error)`. macOS và Linux dùng `syscall.Statfs` (`//go:build darwin || linux`); hệ khác trả lỗi `ErrUnsupported`, tách file như `internal/platform/processgroup`

- `Local` là `media`, `AfterChapter` là `refresher.afterChapterDownloaded`, `AfterDownload` là `refresher.afterLibraryChanged`, giống lượt tải từ Udemy.

- [ ] **Step 1:** Viết `TestProgressSurvivesArchiveAndDownload` trong `internal/app`: khoá có `.course.json`, lưu tiến độ và một ghi chú, cất, xoá thư mục khoá, quét lại, tải về: tiến độ và ghi chú gắn đúng bài.
- [ ] **Step 2:** `go test ./internal/app` → FAIL.
- [ ] **Step 3:** Viết phần ghép.
- [ ] **Step 4:** `go test ./internal/app ./internal/platform/...` → PASS. `GOOS=linux go vet ./...` → PASS.

---

### Task 5: API và giao diện

**Files:**
- Create: `web/src/features/archive/DownloadPlanForm.tsx`
- Modify: `api/openapi.yaml`, `httpapi/{archive,archive_test,cloud_guard}.go`, `web/src/api/{archive-queries,types}.ts`, `web/src/features/archive/{ArchiveDialog,ArchiveDialog.test}.tsx`, `archive-selection.ts`, `web/src/features/library/tool-state.ts`, `web/src/app/TransferResult.tsx`

**API:**

| Đường dẫn | Thay đổi |
|---|---|
| `GET /api/courses/{courseId}/archive/plan` | Thêm `downloads` (`dir`, `sizeBytes`, `missingFiles`) và `localFreeBytes` |
| `POST /api/courses/{courseId}/archive/download` với `chapters` | Mới: 202, 400, 404, 409, 422, 502. Vào `libraryOnlyRoutes` |
| `DELETE /api/courses/{courseId}/archive` | Dừng lượt của khoá, cất hay tải đều được |
| `GET /api/archive/runs` | Mỗi lượt thêm `direction` |

409 gồm cả ổ đĩa thiếu chỗ và chương thiếu file trên Drive.

**Giao diện:** hộp thoại Drive có thêm một thanh chọn, chỉ hiện khi có chương để tải:

```
Drive: AWS Cloud Practitioner
  ( Send )  (• Download )
  Chapters 1/3     To download 480 MB     Free 212 GB
  [x] 13 - Cloud Integrations          480 MB
  [ ] 17 - Machine Learning            210 MB
  [-] 19 - Advanced Identity   2 missing  95 MB
                            [Cancel]  [Download]
```

- Mở vào `Send` như hiện nay. Không còn gì để gửi mà có chương để tải thì mở vào `Download`.
- Ở `Download` không chọn sẵn chương nào. `All` bỏ qua chương thiếu file.
- `To download` lớn hơn `Free` thì nút tắt, số `Free` màu đỏ.
- Đang tải: nhãn nút trên thẻ `Drive 42%`, dòng chú `Downloading 12/58 files`. Kết quả ghi `58 downloaded`.
- `ChapterPicker` thêm trạng thái không chọn được cho từng chương; hộp thoại R2 không đổi.
- Lượt tải xong thì tải lại danh sách khoá, vì số bài và dung lượng đã đổi.

- [ ] **Step 1: Viết test hỏng.**

```go
func TestDownloadingAChapterBringsItBack(t *testing.T)
// POST download 202; runs tới done với direction download; GET /api/courses/{id} có chương đó
// bổ sung vào TestArchiveErrorsHaveTheirOwnStatus: chương thiếu file 409, chương lạ 400
```

```tsx
it('offers only the chapters that are not on this machine')
it('cannot pick a chapter with files missing on Drive')
it('cannot download more than the free space here')
```

- [ ] **Step 2:** Chạy test Go và web → FAIL.
- [ ] **Step 3:** Sửa `openapi.yaml`, chạy `task gen`, viết phần còn lại.
- [ ] **Step 4:** Xem hộp thoại ở 1200 px và 375 px: hai chế độ, chương thiếu file, đang tải, lỗi.
- [ ] **Step 5:** `task lint:go`, `task lint:web`, `task test:go`, `task test:web`, `task build` → PASS, ngoài các lỗi lint có sẵn ở file không đụng tới.
- [ ] **Step 6:** Sửa `drive-archive.md` theo bảng "Khác với thiết kế".

---

### Task 6: Thử thật cùng An

Dùng lại dữ liệu thử đang có trong `Udemy Studiozzzz` trên Drive: năm chương AWS và một chương Backend. App thử chạy cổng riêng, thư viện là bản chép, không đụng thư viện thật và home server. An đăng nhập Google lại một lần.

- [ ] **Step 1:** Chép hai khoá, tính MD5 mọi file, lưu tiến độ và một ghi chú ở chương 13. Xoá chương 13 và 17 trong bản chép, tải về từ giao diện. So từng file với MD5 ban đầu; tiến độ và ghi chú còn nguyên, mở xem được video.
- [ ] **Step 2:** Đo thời gian tải một chương nhiều file nhỏ và một chương video lớn, ghi vào đây.
- [ ] **Step 3:** Dừng giữa chương, khởi động lại app, tải lại: thư viện không thấy chương dở, file đã xong không tải lại.
- [ ] **Step 4:** Ngắt mạng qua proxy giữa một video lớn, ngắn và dài hơn một phút: tự chạy tiếp, MD5 đúng.
- [ ] **Step 5:** Xoá cả thư mục khoá Backend trong bản chép, tải lại bằng API: khoá hiện lại với chương 04, tên và ảnh bìa như cũ.
- [ ] **Step 6:** An đưa một video của chương 19 vào thùng rác Drive: hộp thoại ghi `1 missing` và không cho chọn. Khôi phục file thì tải được. Đây cũng là phần chưa thử của bước 3.
- [ ] **Step 7:** Trong lúc cất một khoá, tải một chương của khoá kia: hai lượt chạy cùng lúc.
- [ ] **Step 8:** So mọi file có sẵn trong bản chép trước và sau: không đổi.

Dữ liệu thử trên Drive giữ lại cho bước 5.
