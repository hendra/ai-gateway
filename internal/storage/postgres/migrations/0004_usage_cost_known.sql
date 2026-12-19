-- +goose Up
ALTER TABLE usage_records ADD COLUMN IF NOT EXISTS cost_known BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE usage_records DROP COLUMN IF EXISTS cost_known;
