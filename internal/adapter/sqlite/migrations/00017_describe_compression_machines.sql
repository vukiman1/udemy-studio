-- +goose Up
ALTER TABLE compression_machines ADD COLUMN host_name TEXT NOT NULL DEFAULT '';
ALTER TABLE compression_machines ADD COLUMN host_os TEXT NOT NULL DEFAULT '';
ALTER TABLE compression_machines ADD COLUMN host_cpu TEXT NOT NULL DEFAULT '';
ALTER TABLE compression_machines ADD COLUMN host_cores INTEGER NOT NULL DEFAULT 0;
ALTER TABLE compression_machines ADD COLUMN host_memory_bytes INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE compression_machines DROP COLUMN host_memory_bytes;
ALTER TABLE compression_machines DROP COLUMN host_cores;
ALTER TABLE compression_machines DROP COLUMN host_cpu;
ALTER TABLE compression_machines DROP COLUMN host_os;
ALTER TABLE compression_machines DROP COLUMN host_name;
