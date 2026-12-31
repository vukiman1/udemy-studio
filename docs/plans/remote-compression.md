# Plan: nén phân tán — nhờ Mac nén H.265 cùng server

Ngày lập: 2026-12-23 · Nhánh: `feat/remote-compression` (tách từ `develop`)

## 1. Mục tiêu

```
              hàng chờ nén (các khoá đã bấm "Nén")
   khoá A: ch1 ch2 ch3 …          …          khoá C: … ch8 ch9
   ───────────────────────────────────────────────────────────
   server  ──▶ từ đầu đi xuống                 từ cuối đi lên ◀── Mac mini, MacBook
   (libx265 như hiện nay)                      (cùng lệnh libx265, qua Tailscale)
```

- Server vẫn nén như hiện nay, không đổi tham số (`libx265 -crf 28 -preset fast`).
- Mỗi Mac chạy **một lệnh** trong terminal. Script nhận từng **chương** từ cuối hàng chờ, tải video về, nén, rồi gửi trả **từng video**.
- Server kiểm tra từng video nhận về rồi mới thay bản gốc.
- Hai bên gặp nhau ở giữa thì xong.

Vì sao đáng làm:

| | Tốc độ nén 1080p (libx265 fast) |
|---|---|
| Server (i5-6440HQ, giới hạn 75% CPU) | ~0,6–1x thời gian thực (đo 2026-12-21) |
| Mac Apple Silicon | ~3,5–4x (con số đã đo, ghi trong `transcode/service.go`) |

Thư viện hiện có 981 video, 67 GB. Ước lượng thô: server nén một mình mất khoảng 6–10 ngày. Thêm Mac mini M4 thì còn khoảng 1,5–2 ngày. Video bài giảng chỉ khoảng 1 Mbps, nên thời gian truyền rất nhỏ so với thời gian nén.

**Không làm** trong plan này:

- (Bỏ ngày 2026-12-29: trước đây plan không cho máy nén đi qua Cloudflare. Chủ máy chọn dùng thẳng domain cho tiện, xem mục 2.)
- Không tự nén cả thư viện. Chỉ nén các khoá đã bấm "Nén".
- Không dùng AI để kiểm tra video. Không có thùng rác. Video hỏng thì xoá đi rồi tải lại khoá, vì bước tải đã tự bỏ qua video có sẵn và chỉ tải video còn thiếu.
- Không hỗ trợ Windows. Máy nén là macOS hoặc Linux.

## 2. Nguyên tắc an toàn

- **Máy nén không bao giờ ghi vào bản gốc.** Nó chỉ tải về một bản sao. Server nhận kết quả vào file tạm ẩn (`.<tên>.h265.remote.tmp`, đã bị lệnh quét thư viện bỏ qua), kiểm tra đạt mới `rename` đè lên bản gốc. Đây là cách `compressFile` đang làm cho bước nén trên server.
- **Không bao giờ nén trùng.** Mỗi video phải có khoá trong SQLite thì mới được nén, kể cả bước nén trên server.
- **Lỗi ở đâu cũng không mất bản gốc.** Mac tắt, mất mạng, ffmpeg lỗi hay gửi file hỏng: khoá hết hạn, video quay lại hàng chờ, bản gốc giữ nguyên.
- **Máy nào cũng phải được duyệt mỗi lần chạy.** Lệnh dán vào máy là cố định, công khai và không chứa bí mật gì (`/join`). Nó chỉ xin một token phiên, và token đó chỉ có hiệu lực sau khi bấm Approve trên web. Tối đa 3 máy chờ cùng lúc, 10 lần xin mỗi địa chỉ và 60 lần tổng cộng trong 10 phút, mỗi yêu cầu sống 10 phút; tắt "New machines can ask" thì không ai xin được.
- **Máy cũ:** chỉ được nhận ra khi trùng cả tên máy, CPU và số nhân. Dùng tên của một máy khác thì thẻ duyệt cảnh báo.
- **Máy gửi gì khi xin:** tên máy, hệ điều hành, CPU, số nhân, RAM, mức CPU đang bận và RAM trống. Script in ra đúng những gì đã gửi. Không gửi vị trí, số serial, địa chỉ MAC, tên người dùng, danh sách phần mềm. Địa chỉ IP chỉ nằm trong bộ nhớ để giới hạn số lần xin, không lưu, không ghi log.
- **Token phiên chết theo phiên.** Thoát script thì token bị huỷ và video được trả lại ngay. Tắt đột ngột thì token hết hạn sau 30 phút im lặng, còn khoá video vẫn hết hạn sau 3 phút. Bấm Approve cho lần chạy mới thì lần chạy cũ của máy đó dừng. Server chỉ lưu SHA-256 của token phiên trong `compression_machines`; yêu cầu đang chờ chỉ nằm trong bộ nhớ, nên khởi động lại server thì máy đang chờ phải chạy lại lệnh, còn máy đã duyệt vẫn chạy tiếp.
- **Qua domain:** Cloudflare Access bỏ qua đăng nhập cho đúng `/join`, `/new`, `/api/compression/claims`, `/api/compression/session`, `/api/compression/worker.sh` và `/api/compression/worker.ps1`; trang web, các route quản lý máy và route duyệt vẫn phải đăng nhập.
- **Tắt mặc định.** Chưa duyệt máy nào thì mọi request vào API máy nén đều bị trả 401.

## 3. Thiết kế

### 3.1 Khoá video (lease)

Migration mới `00010_create_compression_leases.sql`:

```sql
CREATE TABLE compression_leases (
    video_path   TEXT PRIMARY KEY,
    claim_id     TEXT NOT NULL,      -- 'server' hoặc id ngẫu nhiên của một lần nhận việc
    worker_name  TEXT NOT NULL,      -- 'server', 'mac-mini-ca-an', …
    source_size  INTEGER NOT NULL,   -- để biết bản gốc có bị đổi trong lúc nén không
    source_mtime INTEGER NOT NULL,   -- Unix nano giây
    expires_at   INTEGER NOT NULL    -- Unix mili giây, để so sánh hết hạn bằng số
) STRICT;
```

- Lấy khoá trong một transaction gồm hai bước: xoá khoá đã hết hạn của video đó, rồi `INSERT … ON CONFLICT DO UPDATE … WHERE claim_id = excluded.claim_id`. Hai bên không thể cùng giữ một video. (sqlc không xử lý được tham số trong `ON CONFLICT … WHERE`, nên không gộp được thành một câu.)
- Hạn khoá là 3 phút. Máy nén gửi heartbeat 30 giây một lần để gia hạn. Server tự gia hạn khoá của chính mình mỗi phút trong lúc nén; mất khoá thì dừng nén video đó và giữ bản gốc.
- Khoá hết hạn thì video quay lại hàng chờ. Kết quả gửi về muộn cho một khoá đã mất thì bị từ chối (409).
- Khi khởi động, server bỏ hết các khoá `server` còn sót lại từ lần chạy trước.

Migration `00011_create_compression_history.sql` ghi lại ai nén video nào: `video_path, worker_name, finished_at, bytes_before, bytes_after`. Phase 2 thêm cột `ssim_min`. Bảng này giúp tìm lại video do một máy nén nếu sau này phát hiện lỗi.

### 3.2 Chia việc

- Hàng chờ vẫn là `Service.queue`/`plans`, nằm trong bộ nhớ.
- **Server** duyệt từ đầu như hiện nay. Trước mỗi video nó lấy khoá `server`. Video đang bị máy khác khoá thì để lại, chưa tính vào kết quả.
- **Máy nén** gọi `claim` và nhận **chương cuối cùng** còn video chưa ai khoá: khoá học cuối hàng chờ, rồi lùi dần. Mỗi lần tối đa **15 video hoặc 2 GB**, để mỗi lần mất việc chỉ mất ít. Hai Mac tự nhận hai chương khác nhau.
- Khi server duyệt hết danh sách, run chưa chuyển sang `done` ngay. Nó chờ các video đã để lại: máy nén gửi kết quả thì cộng vào, máy nén trả lại hoặc để khoá hết hạn thì server tự nén video đó. Server kiểm tra lại mỗi 30 giây, và ngay khi có kết quả hoặc video được trả lại.
- Video máy nén làm hỏng (báo lỗi, hoặc kết quả không qua bước kiểm tra 3.4) chỉ còn server nén, không giao cho máy nào nữa.
- Kết quả từ máy nén được cộng vào `Run` (`Finished`, `BytesBefore`/`BytesAfter`, `Skipped`/`Failed`), nên thanh tiến độ hiện có vẫn đúng.
- Server nhớ hàng chờ trong bảng `compression_queue`: khởi động lại thì tự lập kế hoạch lại và nén tiếp các video còn thiếu; chỉ khi bấm Stop thì khoá mới bị bỏ khỏi hàng chờ. Khoá vẫn còn trong SQLite, nên kết quả gửi về với khoá còn hạn vẫn được nhận và thay file.

### 3.3 API máy nén

Khai báo trong `api/openapi.yaml`. Mọi route dưới `/api/compression/claims` cần `Authorization: Bearer <token>`: thiếu, sai, chưa duyệt hoặc phiên đã hết trả 401. Token cho biết đó là máy nào. Ở chế độ `--lan`, các route này không cần mã LAN vì đã có token.

| Route | Việc |
|---|---|
| `GET /api/compression/machines` | Danh sách máy kèm tiến trình, cấu hình, tải CPU và nhiệt độ; các máy đang xin; `acceptsRequests`. |
| `DELETE /api/compression/machines/{id}` | Xoá máy: token hết hiệu lực, video nó giữ trả về hàng chờ. |
| `GET /join`, `GET /new` | Script xin kết nối (Windows hay Mac/Linux tuỳ `User-Agent`); trang hiện lệnh để dán. Không cần đăng nhập. |
| `POST /api/compression/session` | Script xin kết nối, body `{name, os, cpu, cores, memoryBytes, cpuPercent, freeMemoryBytes}`. Trả `201 {token}`, token này còn phải chờ duyệt; `403` khi đang tắt, `429` khi quá nhiều. |
| `GET /api/compression/session` | Script hỏi 3 giây một lần: `{state: waiting/approved/rejected, machineName}`. Ngừng hỏi 30 giây thì yêu cầu bị bỏ. |
| `DELETE /api/compression/session` | Script thoát: huỷ token phiên, trả video. |
| `POST /api/compression/requests/{id}` | Web trả lời yêu cầu, body `{isApproved, name}`. Tên đã có thì dùng lại máy đó, tên mới thì thêm máy. |
| `PUT /api/compression/requests` | Bật tắt việc cho máy xin kết nối. Tắt thì bỏ các yêu cầu đang chờ. |
| `PATCH /api/compression/machines/{id}` | Bật tắt tự merge cho một máy (mặc định tắt). |
| `GET /api/compression/staged`, `GET /api/compression/staged/{id}/video` | Các bản nén chờ merge; phát một bản để so với bản gốc. |
| `POST /api/compression/staged/merge`, `/discard` | Thay bản gốc bằng bản nén (không hoàn tác được); hoặc xoá bản nén, giữ bản gốc. |
| `GET /api/compression/worker.sh` | Script máy nén, địa chỉ server đã điền sẵn. Không cần token. (Phase 3) |
| `GET /api/compression/worker.ps1` | Như trên, cho Windows (PowerShell 5.1 trở lên; máy chưa có ffmpeg thì script tự tải bản riêng về thư mục của nó) |
| `POST /api/compression/claims` | Body `{maxVideos?}`. Trả `200 {claimId, heartbeatSeconds, ffmpegArgs, videos: [{id, chapter, lectureTitle, sizeBytes, durationSeconds}]}` hoặc `204` khi hết việc. |
| `GET /api/compression/claims/{claimId}/videos/{videoId}/source` | Tải bản gốc qua `http.ServeContent`, hỗ trợ `Range` để tải tiếp khi đứt mạng. |
| `POST /api/compression/claims/{claimId}/heartbeat` | Body `{videos: [{id, state: downloading/encoding/uploading, encodedSeconds}], load?: {cpuPercent, encodePercent?, celsius?, thermalState?}}`. Gia hạn mọi khoá của claim; trả 409 khi claim không còn giữ video nào. Phase 4 dùng phần tiến độ để hiện trên trang Nén. |
| `PUT /api/compression/claims/{claimId}/videos/{videoId}/result` | Body là file mp4, header `X-Content-SHA256`. Server ghi ra file tạm, kiểm tra, rồi trả `{outcome: compressed/notWorthIt/failed, reason}` và bỏ khoá. Gửi theo từng phần 48 MB (header `X-Upload-Offset`, `X-Upload-Length`; phần chưa cuối trả 202) vì Cloudflare chỉ nhận tối đa 100 MB mỗi request. Gửi lại phần cuối thì nhận lại đúng kết quả cũ. Sai hash trả 400 và giữ khoá để gửi lại. Khoá đã mất trả 409. |
| `POST /api/compression/claims/{claimId}/videos/{videoId}/failure` | Máy nén báo nén lỗi. Video được trả về hàng chờ. |
| `DELETE /api/compression/claims/{claimId}` | Trả lại các video chưa làm, khi bấm Ctrl+C. |

- `videoId` là lecture id có sẵn trong catalog. Đường dẫn thật không gửi cho máy nén.
- Tham số ffmpeg (`ffmpegArgs`) do server gửi xuống. Server và máy nén dùng chung một nguồn: hằng số trong `adapter/ffmpeg/encode.go` được tách thành một danh sách.

### 3.4 Kiểm tra trước khi thay

Theo thứ tự, sai ở bước nào thì dừng ở đó, xoá file tạm và giữ bản gốc:

1. Khoá vẫn thuộc `claimId` này và chưa hết hạn.
2. SHA-256 khớp với header máy nén gửi kèm. Server ngừng nhận khi file đã to bằng bản gốc, vì khi đó chắc chắn không đáng giữ.
3. `ffprobe`: codec `hevc`, độ dài lệch ≤ 0,5 s, **cùng độ phân giải** với bản gốc (thêm `Width`/`Height` vào `transcode.Media`). Sai ở đây là lỗi của bản nén: video quay về cho server tự nén. Không nhỏ hơn bản gốc thì ghi vào `compression_skips` như hiện nay.
4. Bản gốc chưa bị đổi: size và mtime vẫn bằng lúc nhận khoá.
5. **SSIM tại 10 thời điểm** chia đều trên video, mỗi điểm lệch ngẫu nhiên trong đoạn của nó. Mỗi điểm so các khung hình trong 0,2 giây (khoảng 6 khung) của bản nén với bản gốc, rồi lấy trung bình. Đạt khi trung bình ≥ 0,90 và không điểm nào < 0,80.
6. Ngay trước khi thay, gia hạn khoá lần nữa; khoá đã mất thì không thay. Đạt hết thì `rename` đè bản gốc, ghi vào `compression_savings` và `compression_history` (kèm `ssim_min`), rồi bỏ khoá.

**Vì sao ngưỡng SSIM thấp.** Hiệu chỉnh ngày 2026-12-23 trên ba loại bài giảng cho thấy SSIM không phân biệt được bản nén tốt với bản nén chất lượng thấp, vì điểm phụ thuộc vào nội dung:

| Bài giảng | Bản nén đúng (CRF 28) | Bản nén kém | Bản nén hỏng |
|---|---|---|---|
| Quay người (Go) | TB 0,969–0,978, thấp nhất 0,913 | CRF 40: TB 0,96 | Hỏng byte: TB 0,68–0,77, thấp nhất 0,49 |
| Slide (AWS) | TB 0,999 | CRF 40: TB 0,996 | Che nửa khung: TB 0,70 |
| Quay màn hình (Spring) | TB 0,995, thấp nhất 0,993 | CRF 45: TB 0,96 | |

Chất lượng đã được đảm bảo vì máy nén dùng đúng `ffmpegArgs` của server. Bước SSIM chỉ cần bắt **bản nén hỏng**: khung hình vỡ, sai đoạn, lỗi khi giải mã. Ngưỡng 0,90/0,80 nằm giữa hai nhóm, cách xa cả hai.

Bỏ cách so một khung hình (`-frames:v 1`) vì ffmpeg đôi khi thoát trước khi bộ lọc ssim ghi kết quả.

**Chờ merge** (mặc định): bước 6 chuyển bản nén vào chỗ chờ của máy thay vì thay ngay; `compression_savings` và `compression_history` chỉ ghi khi merge. Xem 3.6.

### 3.5 Script máy nén

Chạy bằng:

```sh
curl -fsS http://homeserver:8765/join | bash
```

Windows: `irm http://homeserver:8765/join | iex`. Script nhỏ này xin kết nối và chờ duyệt, được duyệt mới tải `worker.sh` hoặc `worker.ps1` về chạy, truyền token phiên qua biến môi trường `UDEMY_STUDIO_WORKER_TOKEN`.

App chỉ nhận `localhost`, địa chỉ IP và các tên trong `UDEMY_STUDIO_PUBLIC_HOST` (server hiện có `homeserver`); tên khác bị trả 403.

Được duyệt rồi, script làm liên tục cho tới khi hết việc hoặc bị Ctrl+C:

```
lặp:
  nhận 1 chương (tối đa 15 video / 2 GB)
    video 1: tải → nén → gửi trả      (trong lúc nén video 1 thì tải sẵn video 2)
    video 2: nén → gửi trả
    … hết chương
  nhận chương tiếp theo, lùi dần lên đầu hàng chờ
hết việc: chờ 60 giây rồi hỏi lại (--once: thoát luôn)
```

- Script là bash, chạy được với bash 3.2 có sẵn trên macOS. Chỉ cần `curl` và `shasum` hoặc `sha256sum`; JSON được đọc bằng `grep`/`sed`, không cần `jq` hay Python. Toàn bộ nằm trong hàm `main` gọi ở dòng cuối, nên khi chạy qua `curl | bash` thì bash đã đọc hết script trước khi chạy.
- Server điền sẵn địa chỉ (lấy từ header `Host` của request tải script) và tag image (`sha-<7 ký tự commit>` của bản đang chạy, hoặc `latest` với bản build local).
- Dùng `ffmpeg` có sẵn trên máy nếu nó có `libx265`. Nếu không thì tự tải bản ffmpeg đã ghim phiên bản và SHA-256 về thư mục làm việc, chỉ script dùng. Không tải được thì dùng `docker run --rm --entrypoint ffmpeg ghcr.io/vukiman1/udemy-studio:<tag>`, mount thư mục làm việc vào cùng đường dẫn. Tuỳ chọn `--docker` để luôn dùng Docker.
- Thư mục làm việc là `~/.cache/udemy-studio-worker/` (`--work-dir` để đổi), và mỗi video được xoá ngay sau khi gửi trả.
- Trong lúc nén một video, script tải sẵn video tiếp theo. Mỗi lúc chỉ nén một video vì x265 đã dùng gần hết các nhân (đo trên Mac mini: khoảng 7,8 nhân bận trong lúc nén), nên bỏ tuỳ chọn `--parallel`. Nén chạy dưới `nice -n 10`. Riêng Windows chạy ở mức ưu tiên thường và tắt tiết kiệm điện cho ffmpeg, vì mức ưu tiên thấp có thể khiến Windows chỉ dùng các nhân tiết kiệm điện. Trên Windows, nếu cả máy bận dưới 60% CPU trong lúc nén một video, script nén hai video cùng lúc, vẫn với tham số ffmpeg của server; các ứng dụng khác chiếm từ 40% CPU thì quay về một video.
- Heartbeat kèm mức CPU và nhiệt độ. Nhiệt độ lấy được không cần quyền admin: Linux đọc `/sys/class/hwmon`, Mac Apple Silicon đọc cảm biến qua `osascript` (không được thì gửi mức `normal/warm/hot/veryHot`). Windows không có.
- Tải bị đứt thì tải tiếp bằng `curl -C -`, tối đa 5 lần. Gửi kết quả bị server báo sai hash hoặc mất mạng thì gửi lại, tối đa 3 lần.
- Một tiến trình chạy nền gửi heartbeat 30 giây một lần, kèm tiến độ đọc từ `ffmpeg -progress`.
- Trên macOS, script chạy dưới `caffeinate -i` để máy không ngủ giữa chừng.
- Bấm Ctrl+C thì script gọi `DELETE /api/compression/session` để kết thúc phiên và trả việc, rồi dọn file tạm. Trên Windows, đóng cửa sổ cũng làm vậy.
- Trên terminal, script hiện toàn màn hình: tiến độ, danh sách video, dung lượng đã tiết kiệm; cấu hình và mức CPU của máy, thời gian còn lại; phím `p` tạm dừng, `s` dừng sau video này, `l` xem log (↑ ↓ để cuộn, `e` chỉ xem lỗi và lần thử lại), `q` hoặc Ctrl+C dừng ngay. `--plain` để in từng dòng như cũ.
- Log ghi từng video: thời gian tải, nén, gửi, server kiểm tra (`checkSeconds` trong câu trả lời), CPU trung bình lúc nén; ffmpeg lỗi thì kèm vài dòng cuối nó báo. 10 lần chạy gần nhất nằm trong `logs/` ở thư mục làm việc.
- Giữa hai lần nhận việc, script hỏi server xem có bản script mới không (`If-None-Match` với `SCRIPT_VERSION`, là hash của script; chưa đổi thì trả 304). Có bản mới, tải đủ và đọc được thì script tự chạy lại bằng bản đó trong cùng cửa sổ, giữ phiên đã duyệt, số liệu và file log. Tải hỏng thì chạy tiếp bản cũ. Trên Windows, `join.ps1` là bên chạy lại, nên `worker.ps1` để bản mới ở `UDEMY_STUDIO_WORKER_UPDATE` rồi thoát.
- Bản nén đã xong nằm trong `unsent/` cho tới khi server trả lời. Mất mạng lâu hoặc bị tắt đột ngột thì lần sau nhận lại đúng video đó, script gửi luôn mà không nén lại; file quá 7 ngày bị xoá.
- Hết việc (`204`) thì script chờ 60 giây rồi hỏi lại. Tuỳ chọn `--once` để thoát luôn khi hết việc.
- Terminal hiện từng dòng: chương, bài, tốc độ nén, dung lượng trước → sau, kết quả kiểm tra của server.

### 3.6 Giao diện

Mục **"Machines"** nằm trong hộp thoại Compress. Đã có: thêm máy, mở từng máy để xem tiến trình, tạo lệnh kết nối, duyệt hoặc từ chối, xoá máy, merge các bản nén đang chờ. Chưa có: tốc độ của từng máy.

**Chờ merge.** Bản nén của máy phụ qua đủ kiểm tra ở 3.4 thì vào `.compressed/<id máy>/` trong thư viện, bản gốc chưa bị đụng tới. Trong trang của máy có Compare, Discard và Merge all; bật Merge automatically thì bản nén thay bản gốc ngay. Video server tự nén vẫn thay ngay.

- Merge chỉ chạy khi bản gốc còn đúng dung lượng và thời gian sửa như lúc nén; nếu không thì chỉ có thể Discard.
- Video đang chờ merge không bị nén lại, kể cả sau khi khởi động lại. Discard khi khoá đang nén thì server nén lại video đó.
- Xoá máy không xoá các bản đang chờ của nó.
- Ổ đĩa chỉ nhẹ đi sau khi merge.

- Connect a machine hiện hai lệnh cố định ở 3.5 kèm nút sao chép, và công tắc New machines can ask.
- Máy xin kết nối hiện trong mục Machines và trên một thẻ nổi ở mọi trang, kèm cấu hình và mức CPU đang bận. Tên máy sửa ngay trên thẻ; máy cũ thì điền sẵn tên cũ.
- Trang của máy hiện cấu hình, và trong lúc nén thì hiện CPU (cả máy, phần nén, ứng dụng khác) cùng nhiệt độ.
- Danh sách máy: tên, lần cuối liên lạc, video đang làm, tốc độ, số video đã xong.
- Công tắc bật hoặc tắt "chờ duyệt", và danh sách video đang chờ duyệt.
- Trên tiến độ của từng khoá học, video đang nén ở máy khác có nhãn tên máy.

### 3.7 Thay đổi theo gói

| Gói | Thay đổi |
|---|---|
| `adapter/sqlite` | 2 migration, `LeaseStore`, `HistoryStore`, lưu token và công tắc duyệt vào settings |
| `adapter/ffmpeg` | Tách tham số x265 dùng chung; `Probe` đọc thêm width và height; `SampledSSIM(a, b, n)` |
| `transcode` | Khoá trong `compressFile`; `Claim`/`Heartbeat`/`AcceptResult`/`Release`; run chờ các khoá của máy nén; kiểm tra 3.4 |
| `transport/httpapi` | Các route ở 3.3, kiểm tra token, phục vụ `worker.sh` từ template nhúng trong binary |
| `web/src/features/compression` | Mục "Máy nén phụ", nhãn máy trong tiến độ, danh sách chờ duyệt |
| `transport/httpapi/worker.sh` | Script máy nén, nhúng bằng `embed` (đặt cạnh `lan_login.html` vì `embed` chỉ đọc được file trong thư mục của gói) |

## 4. Các phase (mỗi phase một PR vào `develop`)

| Phase | Nội dung | Xong khi |
|---|---|---|
| 1 | Khoá video, bảng history, width/height trong `Media`. Server dùng khoá cho chính nó. | Test Go đạt; nén trên server chạy như cũ |
| 2 | API máy nén, token (route tạo token chưa có UI), kiểm tra 3.4 kèm SSIM, hiệu chỉnh ngưỡng | Test đạt; gọi API bằng `curl` tới server chạy local (đã chạy 2026-12-23: server nén chương 1, `curl` nén chương 2, run xong 2/2) |
| 3 | `worker.sh` | Mac mini nén một khoá thử với server chạy local (đã chạy 2026-12-23, kể cả Ctrl+C giữa lúc nén), rồi với homeserver (sau khi phát hành) |
| 4 | Giao diện "Máy nén phụ", nhãn máy, chế độ chờ duyệt | Dùng được hoàn toàn trên trang Nén |

Phát hành: `develop` → `main` → CI build image → tăng tag image trong `homeserver-infra/apps/udemy-studio/compose.yaml` → `make deploy`.

## 5. Rủi ro và việc cần nhớ

- **Tailscale phải đang chạy trên Mac.** Hôm 2026-12-21 Tailscale trên Mac mini bị tắt. Script kiểm tra kết nối tới server trước và báo rõ nếu không vào được.
- **Bản x265 trên Mac (brew) khác bản trên server (Debian).** File ra sẽ hơi khác nhau, nhưng bước kiểm tra 3.4 vẫn áp dụng như nhau.
- **Mạng của server** (Wi-Fi ~80/85 Mbps): trung bình một video ~68 MB tải xuống và ~27 MB gửi lên. Hai Mac chỉ dùng vài Mbps, không ảnh hưởng tới các dịch vụ khác.
- **Server tốn thêm CPU cho bước kiểm tra:** ffprobe, 10 khung hình SSIM và hash, mỗi video vài giây. Các bước này chạy với `nice` như bước nén.
- **Ổ đĩa:** file tạm trên server tối đa bằng số video đang gửi lên cùng lúc. Chế độ chờ duyệt giữ thêm các bản nén, khoảng 40% bản gốc mỗi video.
- **Trang Nén cần làm rõ các chương máy nén đã làm xong**, vì người dùng có thể thấy run chạy "nhảy cóc" khi server bỏ qua các video đang bị khoá.
