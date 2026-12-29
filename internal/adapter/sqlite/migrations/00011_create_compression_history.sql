-- +goose Up
-- Who replaced each video and when, so the encodes of one machine can be found again.
CREATE TABLE compression_history (
    video_path   TEXT PRIMARY KEY,
    worker_name  TEXT NOT NULL,
    finished_at  TEXT NOT NULL,
    bytes_before INTEGER NOT NULL,
    bytes_after  INTEGER NOT NULL,
    -- The lowest SSIM of the sampled frames against the original; NULL for the server's own encodes, which are not sampled.
    ssim_min     REAL
) STRICT;

-- +goose Down
DROP TABLE compression_history;
