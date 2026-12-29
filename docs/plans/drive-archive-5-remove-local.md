# Remove Local Copy And On Drive List Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Xoá các chương đã cất khỏi máy để trống ổ đĩa, và thấy lại mọi khoá chỉ còn trên Drive để tải về khi cần.

**Architecture:** `internal/archive` thêm lượt xoá ngắn, chạy ngay trong một request: đọc lại Drive, kiểm tra từng file, đổi chương sang tên ẩn, kiểm tra lần nữa rồi mới xoá. Một khoá chung (`sync.RWMutex`) không cho nén, dịch, đẩy R2 hay tải Udemy bắt đầu đúng lúc đang xoá. Danh sách On Drive đọc từ bảng `archived_courses`, được dựng lại từ các `studio.json` khi đăng nhập, khi khởi động và khi bấm Refresh.

**Tech Stack:** Go 1.27, Drive API v3 qua `net/http`, `os.Root`, oapi-codegen, React 19, TanStack Query. Không thêm dependency, không thêm bảng SQLite.

**Spec:** [drive-archive.md](drive-archive.md), mục 2, mục 5 ("Nhận ra khoá đã cất", "Xoá bản trên máy", "Chặn va chạm") và bước 5 của mục 8. Bước 4 đã vào `develop` ở PR #92.

## Global Constraints

- **Task 1 là cổng.** Tải về từ Drive thật chưa chạy đúng thì không làm Task 2 trở đi.
- Nhánh `feat/drive-remove-local` từ `origin/develop`, trong worktree riêng. Chép file kế hoạch này sang đó.
- **Không commit, push hay mở PR** cho tới khi An nói "tạo pull".
- Không thêm comment vào code. Chữ trên giao diện bằng tiếng Anh, ngắn, không có câu giải thích.
- **Chỉ xoá khi vừa đọc lại Drive trong chính request đó.** Không bao giờ dựa vào bảng `archived_courses`.
- **Nghi ngờ thì không xoá.** Một file không khớp là cả lượt dừng, chưa xoá gì.
- `.course.json` và `cover.jpg` luôn ở lại máy. Bước này không xoá gì trên Drive.
- Quyền Google giữ nguyên `drive.file`. Vai trò `cloud` không có tính năng này.
- Test chỉ cho hành vi quan trọng. Không test nào gọi Google thật. Mọi lượt thử xoá chạy trên bản chép, không đụng thư viện thật và home server.

## Khác với thiết kế

| Thiết kế | Kế hoạch | Lý do |
|---|---|---|
| Xoá trên Drive: chuyển vào thùng rác, bản duy nhất thì hỏi thêm | **Không làm ở bước này** | Mục 8 không xếp nó vào bước nào. Đây là chỗ duy nhất có thể mất hẳn khoá học, nên tách riêng. Tạm thời xoá tay trên Drive rồi bấm Refresh |
| Đổi tên ẩn rồi xoá | Đổi tên hai lần: `.removing` khi còn kiểm tra, `.removed` khi đã chắc | App tắt giữa chừng thì biết chương nào phải trả lại, chương nào được xoá nốt |
| File không có trong mục lục: không nói | Có file lạ trong chương thì không xoá, báo tên file. `.DS_Store` và `._*` của macOS thì bỏ qua | Thư viện thật đang có 6 file `.DS_Store`. File bạn tự bỏ vào thì không được mất |
| Đọc các `studio.json` mỗi lần đăng nhập và khi bấm Refresh | Thêm một lần mỗi khi app khởi động | Bắt được thay đổi trên Drive trong lúc app tắt |
| Nút Remove hiện sau khi đẩy xong | Là mục thứ ba trong hộp thoại Drive: `Send`, `Download`, `Remove` | Cùng một chỗ chọn chương |

## Review Focus

1. Mục lục trên Drive có một file mà cả Drive lẫn máy đều thiếu: không xoá, vì chương đó sẽ không tải về được. → Task 3
2. App tắt ngay giữa lúc xoá: chương chưa kiểm tra xong trở lại chỗ cũ, chương đã chắc được xoá nốt; không bao giờ hiện nửa chương. → Task 3
3. Bấm Compress đúng lúc đang xoá: hoặc việc nén thấy chương cũ và việc xoá bị từ chối, hoặc ngược lại. → Task 3
4. Hai bản cài cùng cất một khoá: mục lục không mất chương của bản kia. → Task 2
5. Mất mạng, hết phiên hoặc đổi tài khoản Google: không xoá gì, danh sách On Drive cũ vẫn còn. → Task 3, 4

## File Structure

| File | Nhiệm vụ |
|---|---|
| `internal/archive/removal_check.go` | Hàm thuần: chương này xoá được chưa, nếu chưa thì vì file nào |
| `internal/archive/removal.go` | Một lượt xoá, dọn phần dở lúc khởi động |
| `internal/archive/refresh.go` | Dựng lại danh sách khoá trên Drive |
| `web/src/features/archive/RemoveChaptersForm.tsx` | Phần chọn chương để xoá |
| `web/src/features/library/OnDriveSection.tsx` | Mục On Drive ở trang thư viện |

---

### Task 1: Thử tải thật từ Drive, cùng An

Dùng code đang có ở `develop` và dữ liệu thử trong `Udemy Studiozzzz`: chương 02, 13, 17, 19, 23 của AWS và chương 04 của Backend. App thử chạy cổng 8795 sau proxy cắt mạng ở cổng 8797. An đăng nhập Google một lần.

- [x] **Step 1:** Chép hai khoá, tính MD5 mọi file, lưu tiến độ và một ghi chú ở chương 13. Xoá chương 13 và 17 trong bản chép, tải về từ giao diện. Từng file phải giống MD5 ban đầu, tiến độ và ghi chú còn nguyên, video mở xem được.
- [x] **Step 2:** Đo thời gian tải một chương nhiều file nhỏ và một chương video lớn, ghi vào đây.
- [x] **Step 3:** Dừng giữa chương, khởi động lại app, tải lại: thư viện không thấy chương dở, file đã xong không tải lại.
- [x] **Step 4:** Ngắt mạng giữa một video lớn, một lần ngắn và một lần hơn một phút: tự chạy tiếp, MD5 đúng.
- [x] **Step 5:** Xoá cả thư mục khoá Backend trong bản chép, tải lại bằng API: khoá hiện lại với chương 04, tên và ảnh bìa như cũ.
- [x] **Step 6:** Đưa một video của chương 19 vào thùng rác Drive: hộp thoại ghi `1 missing` và không cho chọn. Khôi phục file thì tải được.
- [x] **Step 7:** Trong lúc cất một khoá, tải một chương của khoá kia: hai lượt chạy cùng lúc. Sau cùng, mọi file không liên quan trong bản chép không đổi.

Có lỗi thì sửa trong PR riêng, kèm test tái hiện, thử lại rồi mới sang Task 2.

**Kết quả 2026-12-29: đạt.**

- Chương 13 và 17: 97 file, 167,8 MB, khoảng 57 giây. 1.708 file trong bản chép giống hệt lúc đầu, tiến độ và ghi chú còn nguyên, video phát được.
- Dừng sau 13 file, khởi động lại: chương không hiện, lần sau bỏ qua 13 file, tải 43 file còn lại.
- Mất mạng 12 giây: không thấy lỗi. Mất 80 giây: báo `could not reach Google`, tự chạy tiếp và bỏ qua file đã xong.
- Xoá cả khoá Backend: 37 file về đúng, tên và ảnh bìa như cũ, trong lúc chương 18 của AWS đang được cất.
- Đưa `002 Cognito Overview.mp4` vào thùng rác Drive: `1 missing`, không chọn được, API trả 409. Khôi phục rồi tải: 26 file giống hệt.
- Cài mới thì `file_checksums` trống, nên chương đã cất hiện là `Changed` cho tới khi bấm Send một lần; lần đó chỉ tính lại MD5, không gửi lại. Phần xoá ở Task 3 cũng cần bước này.

---

### Task 2: Không ghi đè mục lục của bản cài khác

Hiện nay app đọc `studio.json` một lần lúc bắt đầu cất rồi ghi lại sau mỗi chương. Bản cài khác cất chương mới trong lúc đó thì chương ấy rơi khỏi mục lục. Khi đã có nút xoá, đó là chương app không còn tìm thấy.

**Files:**
- Modify: `internal/adapter/googledrive/{course_vault,course_vault_test}.go`, `internal/archive/{upload,service,service_test}.go`, `internal/archive/archivetest/vault.go`, `internal/transport/httpapi/archive.go`

**Interfaces:**
- `Shelf.ReadCatalog` tìm lại `studio.json` trên Drive mỗi lần gọi, không dùng kết quả của `Open`. Chữ ký giữ nguyên.
- Produces: `var ErrCatalogChanged = errors.New("the chapter was changed on Drive by another app; try again")`, trả 409.
- Trước mỗi lần ghi, `sendChapter` đọc lại mục lục. Chương đang gửi đã khác lúc đầu lượt thì `ErrCatalogChanged`. Không thì ghép chương vào bản vừa đọc rồi ghi.

- [x] **Step 1: Viết test hỏng.**

```go
func TestChaptersSentByAnotherAppStayInTheCatalog(t *testing.T)
// bản kia ghi chương 02 vào studio.json trong lúc bản này gửi chương 01: mục lục cuối có cả hai
// bản kia đổi chính chương 01: ErrCatalogChanged, mục lục của bản kia còn nguyên

func TestCatalogMadeByAnotherAppMeanwhileIsFound(t *testing.T) // googledrive
// studio.json xuất hiện sau Open: ReadCatalog thấy, WriteCatalog ghi vào file đó, không tạo file thứ hai
```

- [x] **Step 2:** `go test ./internal/archive ./internal/adapter/googledrive` → FAIL.
- [x] **Step 3:** Viết code.
- [x] **Step 4:** `go test -race` hai package đó → PASS, không sửa ý nghĩa test cũ.

---

### Task 3: Xoá chương khỏi máy

**Files:**
- Create: `internal/archive/removal_check.go`, `removal.go`, `removal_test.go`
- Modify: `internal/archive/service.go`, `internal/{transcode,translate,publish}` (`Deps`, `Start`), `internal/jobs/manager.go` (`Deps`, `Submit`), `internal/app/{app,archive,compression,translation,publishing,downloads}.go`

**Interfaces:**
- Consumes: `Service.survey`, `CatalogFile.isIntactIn`, `Checksum.isOf`, `Local`
- Produces:

```go
type Removal struct {
	Chapters   int
	FreedBytes int64
}

func (service *Service) Remove(ctx context.Context, courseID string, chapters []string) (Removal, error)

var ErrNotSafeToRemove = errors.New("the chapter cannot be removed from this machine")

func checkRemovable(chapter string, local []coursefiles.File, checksums map[string]Checksum, catalog Catalog, stored []StoredFile) error
```

- `Deps` của `archive` thêm `FileGate sync.Locker`, là đầu ghi của một `sync.RWMutex` tạo trong `app.Run`.
- `Deps` của `transcode`, `translate`, `publish`, `jobs` thêm `StartGate sync.Locker`, là `RLocker()` của khoá đó. `Start` và `Submit` giữ nó từ đầu tới lúc đã xếp hàng xong. Để trống thì constructor dùng `&sync.Mutex{}`.

**Xoá được khi đủ cả bốn điều:**

1. Mọi file của chương trong mục lục còn trên Drive, đúng dung lượng và MD5, kể cả file máy không có.
2. Mọi file trong thư mục chương trên máy đều có trong mục lục. Liệt kê cả file ẩn và file tải dở. Chỉ bỏ qua `.DS_Store` và `._*`.
3. Từng file chưa đổi từ lúc cất: dung lượng và giờ sửa khớp `file_checksums`, MD5 đã lưu khớp mục lục.
4. Không có liên kết hay thứ gì khác ngoài file và thư mục thường.

Lỗi nêu tên file đầu tiên không khớp.

**Một lượt xoá:**

1. Lấy tài khoản, đọc lại Drive bằng `survey`, lưu lại danh sách như `Plan` vẫn làm. Lỗi mạng hay hết phiên thì dừng ở đây.
2. Khoá `FileGate`. Kiểm tra: tài khoản chưa đổi, `BusyWith` rỗng, khoá này không có lượt cất hay tải đang chờ hoặc đang chạy.
3. Liệt kê lại file trên máy và chạy `checkRemovable` cho mọi chương đã chọn. Một chương không đạt thì dừng, chưa đổi gì.
4. Với từng chương: đổi `<khoá>/<chương>` sang `<khoá>/.removing/<chương>`, chạy `checkRemovable` lần nữa trên chỗ mới. Đạt thì đổi sang `<khoá>/.removed/<chương>`. Không đạt thì trả về tên cũ và dừng; các chương trước đó vẫn được xoá.
5. Quét lại thư viện, mở khoá.
6. Xoá `.removed`, và cả `.from-drive` của khoá, vì file trong đó đều tải lại được. Rồi gọi `AfterDownload` để cập nhật mục lục tìm kiếm.

Từ bước 4 trở đi không dừng theo request, để đóng trình duyệt không bỏ dở giữa chừng.

**Lúc khởi động,** trước khi nhận lượt nào: với mọi khoá, xoá `.removed`; chương trong `.removing` thì trả về tên cũ nếu tên đó còn trống. Tên cũ đã có thì để nguyên và ghi log.

- [x] **Step 1: Viết test hỏng**, thư viện là `os.OpenRoot(t.TempDir())`, Drive là `archivetest.Vault`.

```go
func TestRemovedChapterCanBeDownloadedAgain(t *testing.T)
// cất, xoá, tải về: giống từng byte; .course.json và cover.jpg không đổi suốt quá trình
// xoá hết chương: khoá rời thư viện

func TestChapterStaysWhenDriveDoesNotHaveAllOfIt(t *testing.T)
// file mất trên Drive; sai MD5; sai dung lượng; file chỉ có trong mục lục mà cả hai bên đều thiếu

func TestChapterStaysWhenAFileHereIsNotOnDrive(t *testing.T)
// file sửa sau khi cất; file người dùng tự thêm; file .aria2; file ẩn .partial; liên kết
// .DS_Store không cản

func TestNothingIsRemovedWhenOneChapterIsNotSafe(t *testing.T)

func TestFileWrittenDuringTheRemovalPutsTheChapterBack(t *testing.T)
// Local ghi thêm một file ngay trước lần đổi tên đầu: chương trở lại chỗ cũ với cả file mới

func TestInterruptedRemovalIsSettledAtTheNextStart(t *testing.T)
// .removed bị xoá; .removing trở lại chỗ cũ; tên cũ đã có thì cả hai giữ nguyên

func TestRemovalIsRefusedWhileTheCourseIsInUse(t *testing.T)
// đang nén, dịch, đẩy R2, có lượt tải Udemy, đang cất hoặc đang tải từ Drive, đổi tài khoản, mất mạng

func TestWorkCannotStartInTheMiddleOfARemoval(t *testing.T) // internal/app
// giữ FileGate: transcode.Start và jobs.Submit chờ; mở ra thì transcode thấy thư viện mới
```

- [x] **Step 2:** `go test ./internal/archive ./internal/app` → FAIL.
- [x] **Step 3:** Viết code.
- [x] **Step 4:** `go test -race ./internal/archive ./internal/app ./internal/transcode ./internal/translate ./internal/publish ./internal/jobs` → PASS.
- [x] **Step 5:** Bỏ thử từng điều kiện trong bốn điều trên: mỗi lần phải có ít nhất một test hỏng. Khôi phục lại.

---

### Task 4: Danh sách khoá trên Drive

**Files:**
- Create: `internal/archive/refresh.go`, `refresh_test.go`
- Modify: `internal/archive/{vault,service}.go`, `internal/archive/archivetest/vault.go`, `internal/adapter/googledrive/{course_vault,course_vault_test}.go`

**Interfaces:**
- Produces:

```go
Courses(ctx context.Context) ([]string, error) // thêm vào interface Vault: mã các khoá có studio.json

func (service *Service) Refresh(ctx context.Context) error

// Summary thêm
Title        string
SizeBytes    int64 // tổng các chương đã cất
IsHere       bool  // còn ít nhất một chương trên máy
AwayChapters int   // chương đã cất mà máy không có
```

- `Refresh` đọc từng khoá bằng `Vault.Open` và `ReadCatalog`, bốn khoá cùng lúc, giữ lại các chương đã đủ file, rồi lưu vào `archived_courses`.
- Khoá không còn trong `Courses` thì bỏ khỏi bảng. Lấy danh sách bị lỗi thì không bỏ khoá nào.
- Một khoá có `studio.json` hỏng thì ghi log, giữ dòng cũ, các khoá khác vẫn làm tiếp. Khoá đang có lượt chạy thì bỏ qua.
- `Service.Run` thêm vòng thứ ba: mỗi phút xem tài khoản đang đăng nhập đã được làm mới từ khi app khởi động chưa, chưa thì gọi `Refresh`. Lỗi thì chờ 10 phút mới thử lại.
- `Archived` trả cả khoá không còn trên máy.

- [x] **Step 1: Viết test hỏng.**

```go
func TestCoursesOnDriveAreFoundOnANewMachine(t *testing.T)
// SQLite trống, Drive có hai khoá: Archived trả cả hai với tên, dung lượng, IsHere false; tải về được

func TestRefreshForgetsOnlyWhatIsReallyGone(t *testing.T)
// khoá bị xoá trên Drive: biến khỏi danh sách; mất mạng: danh sách giữ nguyên; một studio.json hỏng: khoá kia vẫn cập nhật

func TestCoursesAreListedByTheirCatalog(t *testing.T) // googledrive
// thư mục khoá không có studio.json thì không tính; nhiều trang kết quả; mỗi mã một lần
```

- [x] **Step 2:** `go test ./internal/archive ./internal/adapter/googledrive` → FAIL.
- [x] **Step 3:** Viết code.
- [x] **Step 4:** `go test -race` hai package đó → PASS.

---

### Task 5: API và giao diện

**Files:**
- Create: `web/src/features/archive/RemoveChaptersForm.tsx`, `web/src/features/library/{OnDriveSection,OnDriveSection.test}.tsx`
- Modify: `api/openapi.yaml`, `httpapi/{archive,archive_test,cloud_guard}.go`, `web/src/api/{archive-queries,types}.ts`, `web/src/features/archive/{ArchiveDialog,ArchiveDialog.test,DirectionSwitch,DownloadPlanForm}.tsx`, `archive-selection.ts`, `web/src/features/library/{LibraryPage,CourseCard,CourseThumb}.tsx`, `use-course-archiving.ts`

**API:**

| Đường dẫn | Thay đổi |
|---|---|
| `POST /api/courses/{courseId}/archive/remove` với `chapters` | Mới: 200 `{chapters, freedBytes}`, 400, 404, 409, 422, 502. Vào `libraryOnlyRoutes` |
| `POST /api/archive/refresh` | Mới: 204, 409, 502 |
| `GET /api/archive` | Mỗi khoá thêm `title`, `sizeBytes`, `isHere`, `awayChapters` |

**Thư viện:**

```
Library                                            [Refresh]
  AWS Cloud Practitioner    12/80 lectures · 1.2 GB  (Drive) (20 not here)

On Drive
  FB  Fundamentals of Backend    8 chapters · 1.1 GB   [Download]
```

- Mục On Drive chỉ hiện khi đã đăng nhập và có khoá không còn chương nào trên máy. Thư viện trống mà mục này có khoá thì không hiện "No courses yet".
- `Refresh` ở bản thư viện gọi `/api/archive/refresh`, chỉ hiện khi đã đăng nhập Google.
- `Download` mở hộp thoại Drive, chọn sẵn mọi chương tải được. Đang tải thì nút ghi `Drive 42%`. Hộp thoại nằm ở cấp mục, nên không tự đóng khi chương đầu tiên về tới máy và khoá chuyển lên danh sách trên.
- Ảnh: ô chữ cái đầu có sẵn của `CourseThumb`.

**Hộp thoại Drive:**

```
  ( Send )  ( Download )  (• Remove )
  Chapters 2/3     To free 690 MB
  [x] 13 - Cloud Integrations          480 MB
  [x] 17 - Machine Learning            210 MB
  [-] 19 - Advanced Identity  Changed   95 MB
                  [Cancel]  [Remove from this machine]
                      ↓ bấm lần một
                  [Cancel]  [Remove 2 chapters?]
```

- `Send` hiện khi máy còn chương, `Download` khi có chương máy không có, `Remove` khi có chương đã cất. Chỉ còn một mục thì ẩn thanh chọn.
- `Remove` không bao giờ là mục mở đầu và không chọn sẵn chương nào. Chương chưa cất ghi `Not on Drive`, chương đã đổi ghi `Changed`, cả hai không chọn được.
- Xoá cần hai lần bấm. Đổi lựa chọn thì phải bấm lại từ đầu.
- Xong ghi `Removed 2 chapters · 690 MB`; tải lại danh sách khoá, danh sách On Drive và kế hoạch của khoá.

- [x] **Step 1: Viết test hỏng.**

```go
func TestRemovingAChapterFreesItAndKeepsItOnDrive(t *testing.T)
// POST remove 200; khoá không còn chương đó; GET plan đưa nó vào downloads; GET /api/archive có awayChapters 1
// bổ sung vào TestArchiveErrorsHaveTheirOwnStatus: file đã đổi 409, chương lạ 400
```

```tsx
it('removes only after a second click, and asks again when the choice changes')
it('cannot remove a chapter that changed or is not on Drive')
it('lists the courses that are only on Drive')
it('keeps the dialog open when the course moves back to the library')
```

- [x] **Step 2:** Chạy test Go và web → FAIL.
- [x] **Step 3:** Sửa `openapi.yaml`, chạy `task gen`, viết phần còn lại.
- [x] **Step 4:** Xem ở 1200 px và 375 px: mục On Drive, ba mục của hộp thoại, xác nhận, lỗi.
- [x] **Step 5:** `task lint:go`, `task lint:web`, `task test:go`, `task test:web`, `task build` → PASS, ngoài các lỗi có sẵn đã biết (2 lint Go, 1 prettier, 1 test dịch phụ đề thỉnh thoảng rớt khi máy nặng).
- [x] **Step 6:** Sửa `drive-archive.md` theo bảng "Khác với thiết kế" và mục "Giới hạn mới" bên dưới.

---

### Task 6: Thử xoá thật cùng An

Cùng app thử và bản chép như Task 1, thêm một bản cài thử thứ hai có thư mục dữ liệu trống.

- [x] **Step 1:** Cất hết khoá Backend, xoá 3 chương từ giao diện: ổ đĩa trống thêm đúng dung lượng, phần còn lại không đổi. Tải về: mọi file giống MD5 ban đầu, tiến độ và ghi chú còn nguyên.
- [x] **Step 2:** Xoá hết chương của khoá đó: khoá sang mục On Drive. Tải cả khoá về từ đó, so MD5.
- [x] **Step 3:** Thêm một file vào một chương, sửa một phụ đề ở chương khác: cả hai không xoá được, lỗi nêu đúng tên file.
- [x] **Step 4:** An đưa một file vào thùng rác Drive, rồi thử cả với một thư mục chương: chương đó không xoá được.
- [x] **Step 5:** Ngắt mạng rồi bấm xoá: báo lỗi, không mất gì.
- [x] **Step 6:** Tắt ngang app bằng `kill -9` trong lúc xoá, mở lại: không có nửa chương, không còn thư mục ẩn.
- [x] **Step 7:** Bản cài thứ hai đăng nhập cùng tài khoản: trong khoảng một phút thấy đủ các khoá ở On Drive, tải về được một chương.

**Kết quả 2026-12-29, Drive thật, đạt hết:**

- Xoá 3 chương AWS: trống 193 MB, file khác không đổi. Tải về: 1.374 file giống MD5 gốc, tiến độ và ghi chú còn nguyên.
- Xoá cả 8 chương Backend: trống 6,2 GB trong 3,5 giây, khoá sang On Drive. Tải lại cả khoá: giống MD5 gốc.
- File lạ, phụ đề đã sửa, một file hoặc cả thư mục chương trong thùng rác Drive: đều 409, nêu đúng tên file, không chương nào bị xoá.
- Ngắt mạng: 502, không mất gì, danh sách On Drive vẫn còn.
- `kill -9` ở 3 thời điểm: chương đã rời thư viện thì xoá nốt, chương chưa rời thì về chỗ cũ; không có nửa chương, không còn thư mục ẩn.
- Bản cài thứ hai: 17 giây sau khi đăng nhập thấy đủ hai khoá, tải về giống MD5 gốc. Xoá và tải bằng nút trên giao diện cũng làm ở bản này.


---

## Giới hạn mới

- Xoá một phần khoá thì số bài và phần trăm trên thẻ chỉ tính các chương còn trên máy. Tiến độ vẫn lưu, tải về là hiện lại.
- Google đánh dấu một file là độc hại thì app không tải lại được chương đó. App không biết trước điều này lúc xoá; khi ấy phải tải tay trên Drive.
- Hai bản cài ghi cùng một khoá trong cùng một giây vẫn có thể đè mục lục của nhau, vì Drive không có cách ghi kèm điều kiện. File của chương khác vẫn còn trên Drive; cùng một chương mà hai máy khác nhau thì bản gửi sau thay bản trước. Máy còn chương đó thì cất lại là mục lục đủ; đã xoá khỏi máy rồi thì phải tải tay trên Drive. Vì vậy đừng cất cùng một khoá từ hai máy cùng lúc.
- Lệnh `download` và `subtitles` chạy ngoài app không bị chặn. Đừng chạy chúng trong lúc xoá.

## Sau khi merge

Bản phát hành đầu tiên của cả tính năng cần An đồng ý riêng: đưa `develop` vào `main`, thêm hai biến Google vào compose của home server, An đăng nhập ở đó, và sửa dòng "being built" trên hai trang ở `kimanlab.online`.
