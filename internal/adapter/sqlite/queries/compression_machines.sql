-- name: AddCompressionMachine :execrows
INSERT INTO compression_machines (id, name) VALUES (?, ?) ON CONFLICT (name) DO NOTHING;

-- name: ListCompressionMachines :many
SELECT id, name, token_sha256, last_seen_at, merges_automatically FROM compression_machines ORDER BY name;

-- name: FindCompressionMachine :one
SELECT id, name, token_sha256, last_seen_at, merges_automatically FROM compression_machines WHERE id = ?;

-- name: FindCompressionMachineByName :one
SELECT id, name, token_sha256, last_seen_at, merges_automatically FROM compression_machines WHERE name = ?;

-- name: FindCompressionMachineByToken :one
SELECT id, name, token_sha256, last_seen_at, merges_automatically FROM compression_machines WHERE token_sha256 = ?;

-- name: StartCompressionMachineSession :execrows
UPDATE compression_machines SET token_sha256 = sqlc.arg(token_sha256), last_seen_at = sqlc.arg(last_seen_at) WHERE id = sqlc.arg(id);

-- name: EndCompressionMachineSession :exec
UPDATE compression_machines SET token_sha256 = NULL WHERE token_sha256 = sqlc.arg(token_sha256);

-- name: SetCompressionMachineMerging :execrows
UPDATE compression_machines SET merges_automatically = sqlc.arg(merges_automatically) WHERE id = sqlc.arg(id);

-- name: SeeCompressionMachine :exec
UPDATE compression_machines SET last_seen_at = sqlc.arg(last_seen_at) WHERE name = sqlc.arg(name);

-- name: DeleteCompressionMachine :exec
DELETE FROM compression_machines WHERE id = ?;
