-- name: SaveQueuedCompression :exec
INSERT INTO compression_queue (course_id, chapters) VALUES (?, ?)
ON CONFLICT (course_id) DO UPDATE SET chapters = excluded.chapters;

-- name: RemoveQueuedCompression :exec
DELETE FROM compression_queue WHERE course_id = ?;

-- name: ListQueuedCompressions :many
SELECT course_id, chapters FROM compression_queue ORDER BY position;
