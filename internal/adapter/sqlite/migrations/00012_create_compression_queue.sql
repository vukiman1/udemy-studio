-- +goose Up
-- The courses being compressed or waiting to be, so that a restart carries on with them.
CREATE TABLE compression_queue (
    position  INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id TEXT NOT NULL UNIQUE,
    -- JSON array of the chapter directories chosen.
    chapters  TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE compression_queue;
