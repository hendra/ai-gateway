-- +goose Up
ALTER TABLE routing_traces ADD COLUMN project_id TEXT NOT NULL DEFAULT '';

-- +goose Down
-- SQLite does not support dropping columns in older versions; no-op.
