-- name: SaveStagedCompression :exec
INSERT INTO compression_staged (id, video_path, staged_path, worker_name, staged_at, source_size, source_mtime, bytes_after, ssim_min)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListStagedCompressions :many
SELECT * FROM compression_staged ORDER BY video_path;

-- name: FindStagedCompression :one
SELECT * FROM compression_staged WHERE id = ?;

-- name: FindStagedCompressionOf :one
SELECT * FROM compression_staged WHERE video_path = ?;

-- name: DeleteStagedCompression :exec
DELETE FROM compression_staged WHERE id = ?;
