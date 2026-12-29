-- name: ListArchivedCourses :many
SELECT catalog FROM archived_courses WHERE account_email = ? ORDER BY course_id;

-- name: SaveArchivedCourse :exec
INSERT INTO archived_courses (account_email, course_id, catalog) VALUES (?, ?, ?)
ON CONFLICT (account_email, course_id) DO UPDATE SET catalog = excluded.catalog;

-- name: DeleteArchivedCourse :exec
DELETE FROM archived_courses WHERE account_email = ? AND course_id = ?;

-- name: ListFileChecksums :many
SELECT path, size_bytes, modified_ns, md5 FROM file_checksums WHERE course_id = ?;

-- name: SaveFileChecksum :exec
INSERT INTO file_checksums (course_id, path, size_bytes, modified_ns, md5) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (course_id, path) DO UPDATE SET size_bytes = excluded.size_bytes, modified_ns = excluded.modified_ns, md5 = excluded.md5;
