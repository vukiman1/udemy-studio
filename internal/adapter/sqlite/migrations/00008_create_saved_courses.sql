-- +goose Up
CREATE TABLE saved_courses (
    id         INTEGER PRIMARY KEY,
    course_url TEXT NOT NULL UNIQUE,
    title      TEXT NOT NULL,
    created_at TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE saved_courses;
