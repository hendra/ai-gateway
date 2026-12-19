-- +goose Up
ALTER TABLE routing_traces ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE routing_traces DROP COLUMN IF EXISTS project_id;
