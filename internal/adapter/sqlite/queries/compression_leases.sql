-- name: DeleteExpiredCompressionLease :exec
DELETE FROM compression_leases WHERE video_path = sqlc.arg(video_path) AND expires_at <= sqlc.arg(now);

-- name: AcquireCompressionLease :execrows
INSERT INTO compression_leases (video_path, claim_id, worker_name, source_size, source_mtime, expires_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (video_path) DO UPDATE SET
    claim_id = excluded.claim_id,
    worker_name = excluded.worker_name,
    source_size = excluded.source_size,
    source_mtime = excluded.source_mtime,
    expires_at = excluded.expires_at
WHERE compression_leases.claim_id = excluded.claim_id;

-- name: FindCompressionLease :one
SELECT video_path, claim_id, worker_name, source_size, source_mtime, expires_at
FROM compression_leases WHERE video_path = ?;

-- name: RenewCompressionLease :execrows
UPDATE compression_leases SET expires_at = sqlc.arg(expires_at)
WHERE video_path = sqlc.arg(video_path) AND claim_id = sqlc.arg(claim_id) AND expires_at > sqlc.arg(now);

-- name: RenewCompressionClaim :execrows
UPDATE compression_leases SET expires_at = sqlc.arg(expires_at)
WHERE claim_id = sqlc.arg(claim_id) AND expires_at > sqlc.arg(now);

-- name: ReleaseCompressionLease :exec
DELETE FROM compression_leases WHERE video_path = ? AND claim_id = ?;

-- name: ReleaseCompressionClaim :exec
DELETE FROM compression_leases WHERE claim_id = ?;

-- name: ReleaseCompressionWorker :exec
DELETE FROM compression_leases WHERE worker_name = ?;

-- name: ListCompressionClaim :many
SELECT video_path, claim_id, worker_name, source_size, source_mtime, expires_at
FROM compression_leases WHERE claim_id = sqlc.arg(claim_id) AND expires_at > sqlc.arg(now) ORDER BY video_path;
