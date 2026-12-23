-- name: RecordCompressionHistory :exec
INSERT INTO compression_history (video_path, worker_name, finished_at, bytes_before, bytes_after) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (video_path) DO UPDATE SET
    worker_name = excluded.worker_name,
    finished_at = excluded.finished_at,
    bytes_before = excluded.bytes_before,
    bytes_after = excluded.bytes_after;

-- name: FindCompressionHistory :one
SELECT video_path, worker_name, finished_at, bytes_before, bytes_after FROM compression_history WHERE video_path = ?;
