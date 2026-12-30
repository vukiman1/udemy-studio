-- +goose Up
UPDATE compression_machines SET token_sha256 = NULL;
DELETE FROM settings WHERE key = 'compression_worker_token_sha256';

-- +goose Down
SELECT 1;
