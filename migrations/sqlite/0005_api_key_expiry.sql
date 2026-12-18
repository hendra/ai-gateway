-- +goose Up
ALTER TABLE api_keys ADD COLUMN expires_at TEXT;

-- +goose Down
-- SQLite does not support dropping columns in older versions; no-op.
