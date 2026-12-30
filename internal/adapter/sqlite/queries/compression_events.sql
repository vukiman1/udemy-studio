-- name: RecordCompressionEvent :exec
INSERT INTO compression_events (worker_name, happened_at, kind, video_path, videos, bytes_before, bytes_after, reason)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListCompressionEvents :many
SELECT * FROM compression_events WHERE worker_name = sqlc.arg(worker_name)
ORDER BY happened_at DESC, id DESC LIMIT sqlc.arg(max_events);
