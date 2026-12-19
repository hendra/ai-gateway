-- +goose Up
CREATE TABLE IF NOT EXISTS budget_limits (
    scope TEXT PRIMARY KEY,
    limit_minor_units INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS budget_reservations (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL,
    amount_minor_units INTEGER NOT NULL,
    status TEXT NOT NULL, -- reserved, settled, released, expired
    actual_minor_units INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    settled_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_budget_reservations_scope_status ON budget_reservations(scope, status);

CREATE TABLE IF NOT EXISTS budget_spend (
    scope TEXT PRIMARY KEY,
    spent_minor_units INTEGER NOT NULL DEFAULT 0,
    reserved_minor_units INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- +goose Down
DROP TABLE IF EXISTS budget_spend;
DROP TABLE IF EXISTS budget_reservations;
DROP TABLE IF EXISTS budget_limits;
