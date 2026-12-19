-- +goose Up
ALTER TABLE usage_records ADD COLUMN cost_known INTEGER NOT NULL DEFAULT 0;

-- +goose Down
-- SQLite does not support dropping columns in older versions; no-op.
