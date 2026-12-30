-- +goose Up
-- Verified encodes waiting for the learner to merge them, which replaces the originals.
CREATE TABLE compression_staged (
    id           TEXT PRIMARY KEY,
    video_path   TEXT NOT NULL UNIQUE,
    staged_path  TEXT NOT NULL,
    worker_name  TEXT NOT NULL,
    -- Unix milliseconds.
    staged_at    INTEGER NOT NULL,
    -- The original as it was encoded, to tell whether it changed since.
    source_size  INTEGER NOT NULL,
    source_mtime INTEGER NOT NULL,
    bytes_after  INTEGER NOT NULL,
    ssim_min     REAL NOT NULL
) STRICT;

ALTER TABLE compression_machines ADD COLUMN merges_automatically INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE compression_machines DROP COLUMN merges_automatically;
DROP TABLE compression_staged;
