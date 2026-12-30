-- +goose Up
-- The machines that may help with compression, each with a token of its own.
CREATE TABLE compression_machines (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL UNIQUE COLLATE NOCASE,
    -- NULL until a token is made, or while the machine still presents the one token all machines shared before.
    token_sha256 TEXT UNIQUE,
    -- Unix milliseconds; NULL until it first asks for work.
    last_seen_at INTEGER
) STRICT;

-- Machines that helped with the shared token keep their place in the list, also while they work through this upgrade.
INSERT OR IGNORE INTO compression_machines (id, name)
SELECT hex(randomblob(16)), worker_name
FROM (SELECT worker_name FROM compression_history UNION SELECT worker_name FROM compression_leases)
WHERE worker_name <> 'server';

-- +goose Down
DROP TABLE compression_machines;
