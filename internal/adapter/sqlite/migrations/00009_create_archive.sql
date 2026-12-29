-- +goose Up
CREATE TABLE archived_courses (
    account_email TEXT NOT NULL,
    course_id     TEXT NOT NULL,
    catalog       TEXT NOT NULL,
    PRIMARY KEY (account_email, course_id)
) STRICT;

CREATE TABLE file_checksums (
    course_id   TEXT NOT NULL,
    path        TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    modified_ns INTEGER NOT NULL,
    md5         TEXT NOT NULL,
    PRIMARY KEY (course_id, path)
) STRICT;

-- +goose Down
DROP TABLE file_checksums;
DROP TABLE archived_courses;
