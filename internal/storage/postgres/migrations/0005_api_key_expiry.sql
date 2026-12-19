-- +goose Up
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE api_keys DROP COLUMN IF EXISTS expires_at;
