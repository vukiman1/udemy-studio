-- +goose Up
-- What each machine helping with compression did, for the learner to look back on.
CREATE TABLE compression_events (
    id           INTEGER PRIMARY KEY,
    worker_name  TEXT NOT NULL,
    -- Unix milliseconds.
    happened_at  INTEGER NOT NULL,
    kind         TEXT NOT NULL,
    -- NULL when the event is not about one video.
    video_path   TEXT,
    videos       INTEGER NOT NULL DEFAULT 0,
    bytes_before INTEGER NOT NULL DEFAULT 0,
    bytes_after  INTEGER NOT NULL DEFAULT 0,
    reason       TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX compression_events_by_worker ON compression_events (worker_name, happened_at);

INSERT INTO compression_events (worker_name, happened_at, kind, video_path, videos, bytes_before, bytes_after)
SELECT worker_name, CAST(strftime('%s', finished_at) AS INTEGER) * 1000, 'compressed', video_path, 1, bytes_before, bytes_after
FROM compression_history WHERE worker_name <> 'server';

INSERT INTO compression_events (worker_name, happened_at, kind, video_path, videos, bytes_before, bytes_after)
SELECT worker_name, staged_at, 'compressed', video_path, 1, source_size, bytes_after
FROM compression_staged;

-- +goose Down
DROP TABLE compression_events;
