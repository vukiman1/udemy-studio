-- name: CreateSavedCourse :one
INSERT INTO saved_courses (course_url, title, created_at) VALUES (?, ?, ?)
RETURNING id, course_url, title, created_at;

-- name: UpdateSavedCourseURL :one
UPDATE saved_courses SET course_url = ?, title = '' WHERE id = ?
RETURNING id, course_url, title, created_at;

-- name: UpdateSavedCourseTitle :execrows
UPDATE saved_courses SET title = ? WHERE id = ?;

-- name: DeleteSavedCourse :execrows
DELETE FROM saved_courses WHERE id = ?;

-- name: GetSavedCourse :one
SELECT id, course_url, title, created_at FROM saved_courses WHERE id = ?;

-- name: ListSavedCourses :many
SELECT id, course_url, title, created_at FROM saved_courses ORDER BY id DESC;
