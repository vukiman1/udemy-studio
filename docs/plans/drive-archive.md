# Thiết kế: cất khoá học lên Google Drive

Ngày: 2026-12-29 · Trạng thái: đã duyệt 2026-12-29 · Bước 1 đến 4 đã vào `develop`

## 1. Mục tiêu

Cất các khoá chưa học lên Google Drive để trống ổ đĩa, lúc học thì tải lại ngay trong app.

- App luôn biết mỗi khoá, mỗi chương đang ở máy, ở Drive, hay cả hai.
- Bản trên máy chỉ bị xoá khi Drive đã có đủ file và bạn đồng ý.
- Tiến độ và ghi chú còn nguyên sau khi cất rồi tải về.
- Tiến độ và ghi chú có bản sao lưu trên Drive, để hỏng máy hoặc cài lại vẫn lấy lại được.

**Không làm trong bản này:** nén rar/zip, đồng bộ hai chiều tự động (cả khoá lẫn tiến độ), xem thẳng video từ Drive, nhiều tài khoản Google.

## 2. Bạn sẽ thấy gì

Giao diện app đang dùng tiếng Anh nên nhãn cũng là tiếng Anh.

**Kết nối, làm một lần** (trang Cloud storage, thêm khung Google Drive):

```
Google Drive                         [ Sign in with Google ]
        ↓ bấm
Mở google.com/device, nhập mã   GQVQ-JKEC   [Open Google]  [Cancel]
        ↓ chọn tài khoản, bấm cho phép
ban@gmail.com  ·  38 GB / 200 GB                    [ Sign out ]
Progress & notes  ·  backed up 14:20                 [ Restore ]
```

**Thư viện:**

```
Library
┌──────────────────────────────────────────────────────────────┐
│ Backend Fundamentals    12/80 lectures · 6.2 GB   [Drive]    │
└──────────────────────────────────────────────────────────────┘
On Drive
┌──────────────────────────────────────────────────────────────┐
│ AWS Cloud Practitioner  23 chapters · 4.9 GB   [Download]    │
└──────────────────────────────────────────────────────────────┘
```

- **Drive** mở hộp chọn chương, giống hộp R2 hiện có. Hộp này có ba mục `Send`, `Download`, `Remove`. Xoá khỏi máy cần bấm hai lần, và chỉ chọn được chương đã cất mà chưa đổi.
- **Download** cũng chọn được cả khoá hoặc từng chương. Khoá còn chương trên máy thì tải qua phần `Download` trong hộp thoại Drive; khoá không còn chương nào thì tải từ mục On Drive, chọn sẵn mọi chương.
- Khoá có một phần trên máy nằm ở danh sách trên, kèm nhãn `Drive 15/23` và số chương không có ở máy, như `20 not here`.

## 3. Các cách đã cân nhắc

| Cách | Được | Mất |
|---|---|---|
| **App gọi thẳng Google Drive (chọn)** | Đăng nhập bằng nút, app biết từng khoá, không cài thêm gì | Phải viết phần nói chuyện với Drive |
| App điều khiển rclone | Có sẵn phần truyền file | Thêm một chương trình trong image, vẫn phải lấy token bằng dòng lệnh |
| Dùng rclone riêng | Không phải code | Chỉ thấy file, không biết khoá nào ở đâu |

## 4. Đăng nhập Google

- Dùng kiểu đăng nhập cho TV: app hiện mã, bạn nhập mã trên trang của Google. Cách này chạy được ở mọi địa chỉ. Nút đăng nhập chuyển trang thông thường cần tên miền HTTPS, còn home server đang mở bằng địa chỉ IP nội bộ.
- Quyền xin là `drive.file`: app chỉ thấy file do chính nó tạo.
- App tự giữ và tự gia hạn token, mã hoá bằng `sealedbox` như khoá R2.
- **Việc bạn làm một lần:** tạo một ứng dụng trên Google Cloud, loại "TVs and Limited Input devices", rồi đặt `UDEMY_STUDIO_GOOGLE_CLIENT_ID` và `UDEMY_STUDIO_GOOGLE_CLIENT_SECRET` vào `.env` của server. Repo đang công khai nên hai giá trị này không nằm trong code.
- Ứng dụng đó để loại External, đã Publish ngày 2026-12-29 nên phiên đăng nhập không còn bị cắt sau 7 ngày. Trang chủ và trang chính sách nằm ở `kimanlab.online/udemy-studio/`.
- Bấm Sign out chỉ xoá đăng nhập trên máy đó, không huỷ quyền ở Google, để các bản cài khác không bị đăng xuất theo.
- Giữ nguyên ứng dụng Google này về sau. Đổi sang ứng dụng khác thì app không còn thấy các file đã cất, dù chúng vẫn nằm trên Drive.

## 5. Cách hoạt động

Trên Drive: `Udemy Studio/<khoá>/<chương>/<file>`, giữ nguyên tên file để tự mở được mà không cần app. Mỗi khoá có một `studio.json` liệt kê file, dung lượng và MD5.

**Nhận ra khoá đã cất sau khi đăng nhập**

App gắn một nhãn ẩn riêng (`appProperties`) lên thư mục gốc và từng thư mục khoá, rồi tìm theo nhãn đó chứ không theo tên. Đổi tên hay di chuyển thư mục trên Drive thì app vẫn tìm ra. Nếu chưa có thư mục gốc thì mới tạo.

Trong khoảng một phút sau khi đăng nhập hoặc khởi động, và khi bấm **Refresh**, app đọc các `studio.json` rồi so với máy. Mất mạng thì danh sách cũ vẫn còn, app thử lại sau 10 phút. Một `studio.json` hỏng thì khoá đó giữ thông tin cũ, các khoá khác vẫn cập nhật.

| Trạng thái | Khi nào | Nút |
|---|---|---|
| Chỉ ở máy | Drive chưa có | Drive |
| Đã cất | Hai bên giống nhau | Remove from this machine |
| Có thay đổi | File trên máy đổi sau khi cất, như vừa nén hoặc dịch thêm | Update |
| Chỉ ở Drive | Máy không có | Download |

Với khoá học, app chỉ báo trạng thái, không tự gửi hay tải. Cài app ở máy khác và đăng nhập cùng tài khoản, cùng ứng dụng Google thì cũng thấy đủ các khoá, và lấy lại được tiến độ bằng nút Restore.

**Sao lưu tiến độ và ghi chú**

- Tự chạy sau khi đăng nhập. Khi có thay đổi, app gửi tối đa 10 phút một lần, nên hỏng máy thì mất nhiều nhất khoảng 10 phút cuối.
- Gửi toàn bộ tiến độ và ghi chú của mọi khoá, kể cả khoá chưa cất, trong một file JSON nhỏ: `Udemy Studio/backup/<mã bản cài>.json`.
- Mỗi bản cài app có mã riêng và chỉ ghi file của mình. App mới cài còn trống nên không thể ghi đè bản sao lưu cũ.
- Trước khi ghi, app so file trên Drive với lần gửi cuối của mình. Nếu khác, như khi server vừa được khôi phục từ một bản cũ, app tạo file mới thay vì ghi đè, và gợi ý Restore từ file kia.
- Mỗi ngày app hỏi lại Drive một lần dù không có thay đổi, để gửi lại nếu file sao lưu đã bị xoá.
- Mã bản cài được giữ riêng cho từng tài khoản Google.
- Lỗi mạng thì thử lại ở lượt sau, không chặn việc học. Trang Cloud storage hiện lỗi và giờ sao lưu thành công gần nhất.

**Restore** cho chọn bản sao lưu theo ngày, rồi gộp vào máy trong một transaction chứ không thay thế:

- Tiến độ: lấy bản mới hơn. Bài đã đánh dấu xong ở một trong hai bên thì vẫn là xong.
- Ghi chú: coi là cùng một ghi chú khi trùng bài và trùng lúc tạo, lấy bản sửa sau cùng. Ghi chú máy chưa có thì thêm vào.
- Bấm Restore nhiều lần cho cùng kết quả. Ghi chú đã xoá trên máy mà bản sao lưu còn giữ thì sẽ hiện lại.
- Chỉ chạy khi bạn bấm. Sau khi đăng nhập trên máy chưa có tiến độ nào mà Drive có bản sao lưu, app gợi ý bấm Restore.

**Cất lên**
1. Bỏ qua file đã có trên Drive và chưa đổi.
2. Tính MD5 trước khi gửi và nhớ lại theo dung lượng cùng giờ sửa file. Gửi 4 file cùng lúc theo kiểu nối tiếp được, rồi so với MD5 Drive trả về. File đổi trong lúc gửi thì gửi lại một lần, vẫn khác thì báo lỗi.
3. Ghi lại `studio.json` sau mỗi chương. File đổi tên thì bản tên cũ vào thùng rác Drive. File không còn trên máy thì vẫn được giữ trên Drive.
4. Trước khi ghi `studio.json`, app đọc lại bản mới nhất trên Drive và chỉ sửa chương vừa gửi, để không mất chương do bản cài khác cất. Nếu bản kia vừa đổi đúng chương đó thì app báo lỗi và không ghi.
5. Chương còn file tải dở từ Udemy thì không cất. Mất mạng thì app tự thử lại trong khoảng hai tiếng rồi mới báo lỗi.

Mỗi lúc chỉ cất một khoá và tải về một khoá, các khoá bấm sau xếp hàng chờ. Dừng hoặc khởi động lại app giữa chừng thì bấm lại, chương và file đã xong không gửi lại.

**Xoá bản trên máy** (theo chương, sau khi bạn xác nhận)
1. Hỏi lại Drive: mọi file của chương phải còn đó, đúng dung lượng và MD5.
2. File trên máy phải chưa đổi từ lúc gửi, và không có file tải dở. Có file lạ mà Drive không có thì không xoá và báo tên file; chỉ `.DS_Store` và `._*` của macOS được bỏ qua.
3. Đổi thư mục chương sang thư mục ẩn `.removing`, kiểm tra lại, rồi chuyển sang `.removed` và mới xoá. Thư viện không bao giờ thấy nửa chương.

App tắt giữa chừng thì lần mở sau tự dọn: chương trong `.removing` trở lại chỗ cũ, chương trong `.removed` được xoá nốt.

`.course.json` và `cover.jpg` luôn ở lại máy. Khi không còn chương nào trên máy, khoá chuyển xuống mục On Drive.

**Tải về**
1. Chỉ tải nguyên chương mà máy không có thư mục. Chương thiếu file trên Drive thì hiện ra nhưng không tải được.
2. Kiểm tra ổ đĩa còn đủ chỗ, chừa lại 1 GiB.
3. Tải vào thư mục ẩn `.from-drive` trong khoá, so MD5 từng file.
4. Đủ cả chương mới đổi sang tên thật, nên chương xong là học được ngay.

File đã có trên máy không bao giờ bị ghi đè, kể cả `.course.json` và `cover.jpg`. Bản trên Drive vẫn giữ sau khi tải về. Dừng giữa chừng thì file đã tải xong được giữ trong `.from-drive` để lần sau tải tiếp. Một khoá đang cất không làm khoá khác phải chờ tải về.

**Xoá trên Drive:** chưa làm, vì đây là chỗ duy nhất có thể mất hẳn khoá học. Tạm thời xoá tay trên Drive rồi bấm Refresh.

**Chặn va chạm:** không cất hoặc xoá khoá đang nén, đang dịch hoặc đang đẩy lên R2. Khi có lượt tải nào từ Udemy đang chạy thì chặn với mọi khoá, vì lượt tải chỉ lưu link chứ không lưu thư mục khoá. Chiều ngược lại cũng vậy: trong lúc app đưa chương ra khỏi thư viện, không việc nào khác bắt đầu được. Nếu một việc khác đang bắt đầu thì app từ chối xoá, bấm lại là được.

## 6. Thay đổi trong code

| Phần | Việc |
|---|---|
| `internal/archive` (mới) | Cất, xoá bản trên máy, tải về, trạng thái đang chạy |
| `internal/adapter/googledrive` (mới) | Đăng nhập, gửi, tải, liệt kê, thùng rác, dung lượng |
| `internal/learningbackup` (mới) | Sao lưu định kỳ, gộp khi Restore |
| `internal/publish` | Tách phần liệt kê file khoá và chia chương để cả hai dùng chung |
| SQLite | Bảng `archived_courses` lưu mục lục từng khoá theo tài khoản, dựng lại được từ các `studio.json` trên Drive. Bảng `file_checksums` nhớ MD5 để không phải đọc lại file. Mã bản cài nằm trong bảng `settings` |
| API + web | Đường dẫn `/api/archive…` và `/api/courses/{courseId}/archive`, khung đăng nhập, hộp thoại Drive, mục On Drive |

Thư viện hiện chỉ nhận khoá có thư mục chương, nên khoá cất hết sẽ tự biến khỏi danh sách trên. Bộ quét không phải sửa. Tiến độ và ghi chú nằm trong SQLite, gắn với id Udemy hoặc đường dẫn của bài. Cất rồi tải về không đổi hai thứ này, và app không có chỗ nào xoá tiến độ khi khoá biến mất.

Bản `cloud` trên VPS không có tính năng này, nên tiến độ học trên VPS không được sao lưu.

## 7. Giới hạn cần biết

- Khoá đang ở trên Drive thì không tìm được trong phụ đề và không hiện trong lịch sử học, tới khi tải về.
- Nếu bấm tải khoá đó từ Udemy, app sẽ tải lại các chương thiếu từ Udemy, không lấy từ Drive.
- Sao lưu không phải đồng bộ: học trên hai máy thì tiến độ chỉ gộp lại khi bấm Restore.
- Google giới hạn đẩy lên 750 GB mỗi ngày.
- File bị Google đánh dấu độc hại thì app không tải về; phải tự tải trên Drive.
- Khoá AWS có 1.374 file, phần lớn rất nhỏ. Bước 3 gửi 4 file cùng lúc.
- Xoá một phần khoá thì số bài và phần trăm trên thẻ chỉ tính các chương còn trên máy. Tiến độ vẫn lưu, tải về là hiện lại.
- Google đánh dấu một file là độc hại sau khi đã xoá khỏi máy thì phải tải tay trên Drive. App không biết trước điều này.
- Đừng cất cùng một khoá từ hai máy cùng lúc. Ghi trong cùng một giây vẫn có thể đè mục lục của nhau, và nếu hai máy có hai bản khác nhau của cùng một chương thì file trên Drive cũng bị thay. Máy còn chương đó thì cất lại là đủ.
- Lệnh `download` và `subtitles` chạy ngoài app không bị chặn. Đừng chạy chúng trong lúc xoá.
- Nên nén H.265 trước khi cất. Nén sau khi cất thì phải gửi lại các video đã đổi.

## 8. Thứ tự làm

Mỗi bước là một PR vào `develop`:

1. **Đăng nhập Google** và hiện dung lượng. Đã xong.
2. **Sao lưu và Restore tiến độ, ghi chú**. File nhỏ nên cũng là lần thử đầu cho việc gửi và tải.
3. **Cất lên Drive**, chưa xoá gì trên máy.
4. **Tải về**, thử trên một bản sao: cất, tải về, so từng file với bản gốc.
5. **Xoá bản trên máy** và mục On Drive. Làm sau cùng, khi đường tải về đã chạy đúng.

Test bắt buộc: thiếu file trên Drive thì không xoá, sai MD5 thì không xoá, file đổi sau khi gửi thì không xoá, tải dở thì chương không hiện ra, tiến độ còn nguyên sau một vòng cất và tải về, Restore không làm lùi tiến độ mới hơn hay bỏ dấu đã xong, Restore hai lần không nhân đôi ghi chú.
