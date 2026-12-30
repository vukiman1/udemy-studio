-- name: RecordCompressionHistory :exec
INSERT INTO compression_history (video_path, worker_name, finished_at, bytes_before, bytes_after, ssim_min) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (video_path) DO UPDATE SET
    worker_name = excluded.worker_name,
    finished_at = excluded.finished_at,
    bytes_before = excluded.bytes_before,
    bytes_after = excluded.bytes_after,
    ssim_min = excluded.ssim_min;

-- name: FindCompressionHistory :one
SELECT video_path, worker_name, finished_at, bytes_before, bytes_after, ssim_min FROM compression_history WHERE video_path = ?;

-- name: TotalCompressionHistory :many
SELECT worker_name, COUNT(*) AS videos,
    CAST(SUM(bytes_before) AS INTEGER) AS bytes_before, CAST(SUM(bytes_after) AS INTEGER) AS bytes_after
FROM compression_history GROUP BY worker_name;
