-- +goose Up
-- One encoder at a time per video, whether this server or a machine helping it.
-- Times are Unix milliseconds so that expiry compares as numbers.
CREATE TABLE compression_leases (
    video_path   TEXT PRIMARY KEY,
    claim_id     TEXT NOT NULL,
    worker_name  TEXT NOT NULL,
    source_size  INTEGER NOT NULL,
    source_mtime INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL
) STRICT;

CREATE INDEX compression_leases_claim ON compression_leases (claim_id);

-- +goose Down
DROP TABLE compression_leases;
