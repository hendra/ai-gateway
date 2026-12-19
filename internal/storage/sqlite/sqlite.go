package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/storage"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Store struct {
	DB *sql.DB
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1) // SQLite single-writer friendly default
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	s := &Store{DB: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.DB == nil {
		return nil
	}
	return s.DB.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT (datetime('now')))`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		version := e.Name()
		var exists string
		err := s.DB.QueryRowContext(ctx, `SELECT version FROM schema_migrations WHERE version = ?`, version).Scan(&exists)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("check migration %s: %w", version, err)
		}
		b, err := migrationsFS.ReadFile("migrations/" + version)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", version, err)
		}
		up := extractUp(string(b))
		if strings.TrimSpace(up) == "" {
			return fmt.Errorf("migration %s has no Up section", version)
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx, up); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES (?)`, version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", version, err)
		}
	}
	return nil
}

func extractUp(sqlText string) string {
	// Minimal parser for Goose-style markers.
	upIdx := strings.Index(sqlText, "-- +goose Up")
	if upIdx == -1 {
		return sqlText
	}
	up := sqlText[upIdx+len("-- +goose Up"):]
	downIdx := strings.Index(up, "-- +goose Down")
	if downIdx != -1 {
		up = up[:downIdx]
	}
	return strings.TrimSpace(up)
}

type UsageRecord = storage.UsageRecord

func (s *Store) RecordUsage(ctx context.Context, r UsageRecord) error {
	if r.Currency == "" {
		r.Currency = "USD"
	}
	sim := 0
	if r.Simulated {
		sim = 1
	}
	known := 0
	cost := r.CostMinorUnits
	if r.CostKnown {
		known = 1
		if cost < 0 {
			cost = 0
		}
	} else {
		// Unknown price must not be recorded as a known zero-cost charge.
		cost = 0
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO usage_records (
			id, request_id, project_id, provider, model, prompt_tokens, completion_tokens, total_tokens,
			estimated_cost_minor_units, cost_known, currency, outcome, simulated
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		fmt.Sprintf("ur_%d", time.Now().UnixNano()),
		r.RequestID, r.ProjectID, r.Provider, r.Model,
		r.PromptTokens, r.CompletionTokens, r.TotalTokens,
		cost, known, r.Currency, r.Outcome, sim,
	)
	return err
}

type TraceRecord = storage.TraceRecord

func (s *Store) RecordTrace(ctx context.Context, t TraceRecord) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO routing_traces (request_id, project_id, route, requested_model, provider, model, outcome, attempts_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(request_id) DO UPDATE SET outcome=excluded.outcome, attempts_json=excluded.attempts_json, project_id=excluded.project_id`,
		t.RequestID, t.ProjectID, t.Route, t.RequestedModel, t.Provider, t.Model, t.Outcome, t.AttemptsJSON,
	)
	return err
}

func (s *Store) GetTrace(ctx context.Context, requestID string) (TraceRecord, error) {
	var t TraceRecord
	err := s.DB.QueryRowContext(ctx, `
		SELECT request_id, COALESCE(project_id,''), route, requested_model, provider, model, outcome, attempts_json
		FROM routing_traces WHERE request_id = ?`, requestID).
		Scan(&t.RequestID, &t.ProjectID, &t.Route, &t.RequestedModel, &t.Provider, &t.Model, &t.Outcome, &t.AttemptsJSON)
	return t, err
}

type UsageSummary = storage.UsageSummary

func (s *Store) UsageSummary(ctx context.Context) (UsageSummary, error) {
	return s.UsageSummaryForProject(ctx, "")
}

func (s *Store) UsageSummaryForProject(ctx context.Context, projectID string) (UsageSummary, error) {
	var out UsageSummary
	q := `
		SELECT
			COUNT(*),
			COALESCE(SUM(prompt_tokens),0),
			COALESCE(SUM(completion_tokens),0),
			COALESCE(SUM(total_tokens),0),
			COALESCE(SUM(CASE WHEN cost_known = 1 THEN estimated_cost_minor_units ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN cost_known = 1 THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN cost_known = 0 THEN 1 ELSE 0 END),0)
		FROM usage_records`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	err := s.DB.QueryRowContext(ctx, q, args...).Scan(&out.Requests, &out.PromptTokens, &out.CompletionTokens, &out.TotalTokens, &out.CostMinorUnits, &out.PricedRequests, &out.UnpricedRequests)
	return out, err
}

type APIKey = storage.APIKey

func (s *Store) CreateProject(ctx context.Context, id, name string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO projects(id,name) VALUES(?,?)`, id, name)
	return err
}

func (s *Store) CreateAPIKey(ctx context.Context, k APIKey) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO api_keys(id,project_id,name,prefix,key_hash,expires_at) VALUES(?,?,?,?,?,?)`, k.ID, k.ProjectID, k.Name, k.Prefix, k.KeyHash, nullIfEmpty(k.ExpiresAt))
	return err
}

func (s *Store) RevokeAPIKey(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE api_keys SET revoked_at=datetime('now') WHERE id=? AND revoked_at IS NULL`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("api key not found or already revoked")
	}
	return nil
}

func (s *Store) GetAPIKeyByID(ctx context.Context, id string) (APIKey, error) {
	var k APIKey
	err := s.DB.QueryRowContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,COALESCE(revoked_at,''),COALESCE(expires_at,'') FROM api_keys WHERE id=?`, id).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.KeyHash, &k.CreatedAt, &k.RevokedAt, &k.ExpiresAt)
	return k, err
}

func (s *Store) RotateAPIKey(ctx context.Context, oldID string, newKey APIKey) (APIKey, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return APIKey{}, fmt.Errorf("begin rotate: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var old APIKey
	err = tx.QueryRowContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,COALESCE(revoked_at,''),COALESCE(expires_at,'') FROM api_keys WHERE id=?`, oldID).
		Scan(&old.ID, &old.ProjectID, &old.Name, &old.Prefix, &old.KeyHash, &old.CreatedAt, &old.RevokedAt, &old.ExpiresAt)
	if err != nil {
		return APIKey{}, err
	}
	if old.RevokedAt != "" {
		return APIKey{}, fmt.Errorf("api key already revoked")
	}
	res, err := tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at=datetime('now') WHERE id=? AND revoked_at IS NULL`, oldID)
	if err != nil {
		return APIKey{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return APIKey{}, fmt.Errorf("api key not found or already revoked")
	}
	if newKey.ProjectID == "" {
		newKey.ProjectID = old.ProjectID
	}
	if newKey.Name == "" {
		newKey.Name = old.Name
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_keys(id,project_id,name,prefix,key_hash,expires_at) VALUES(?,?,?,?,?,?)`, newKey.ID, newKey.ProjectID, newKey.Name, newKey.Prefix, newKey.KeyHash, nullIfEmpty(newKey.ExpiresAt)); err != nil {
		return APIKey{}, err
	}
	if err := tx.Commit(); err != nil {
		return APIKey{}, err
	}
	newKey.ProjectID = old.ProjectID
	if newKey.Name == "" {
		newKey.Name = old.Name
	}
	return newKey, nil
}

func (s *Store) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,COALESCE(revoked_at,''),COALESCE(expires_at,'') FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.KeyHash, &k.CreatedAt, &k.RevokedAt, &k.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) LookupAPIKey(ctx context.Context, keyHash string) (APIKey, error) {
	var k APIKey
	err := s.DB.QueryRowContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,COALESCE(revoked_at,''),COALESCE(expires_at,'') FROM api_keys WHERE key_hash=?`, keyHash).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.KeyHash, &k.CreatedAt, &k.RevokedAt, &k.ExpiresAt)
	return k, err
}

func nullIfEmpty(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

type Project = storage.Project

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, created_at FROM projects ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type AuditLog = storage.AuditLog

func (s *Store) RecordAuditLog(ctx context.Context, a AuditLog) error {
	if a.Metadata == "" {
		a.Metadata = "{}"
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO audit_logs (id, actor_type, actor_id, action, target_type, target_id, project_id, metadata_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ActorType, a.ActorID, a.Action, a.TargetType, a.TargetID, a.ProjectID, a.Metadata,
	)
	return err
}

func (s *Store) ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, actor_type, actor_id, action, target_type, target_id, project_id, metadata_json, created_at FROM audit_logs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditLog
	for rows.Next() {
		var a AuditLog
		if err := rows.Scan(&a.ID, &a.ActorType, &a.ActorID, &a.Action, &a.TargetType, &a.TargetID, &a.ProjectID, &a.Metadata, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type UsageRecordRow = storage.UsageRecordRow

func (s *Store) ListUsageRecords(ctx context.Context, projectID string, limit int) ([]UsageRecordRow, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q := `SELECT request_id, COALESCE(project_id,''), provider, model, prompt_tokens, completion_tokens, total_tokens, estimated_cost_minor_units, cost_known, currency, outcome, simulated, created_at
		FROM usage_records`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageRecordRow
	for rows.Next() {
		var r UsageRecordRow
		var sim int
		var known int
		if err := rows.Scan(&r.RequestID, &r.ProjectID, &r.Provider, &r.Model, &r.PromptTokens, &r.CompletionTokens, &r.TotalTokens, &r.CostMinorUnits, &known, &r.Currency, &r.Outcome, &sim, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Simulated = sim == 1
		r.CostKnown = known == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

type BudgetState = storage.BudgetState
type ProviderCredential = storage.ProviderCredential

func (s *Store) UpsertBudgetLimit(ctx context.Context, scope string, limit int64) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO budget_limits(scope, limit_minor_units, updated_at) VALUES(?, ?, datetime('now'))
		ON CONFLICT(scope) DO UPDATE SET limit_minor_units=excluded.limit_minor_units, updated_at=datetime('now')`, scope, limit)
	return err
}

func (s *Store) GetBudgetState(ctx context.Context, scope string) (BudgetState, error) {
	var st BudgetState
	st.Scope = scope
	_ = s.DB.QueryRowContext(ctx, `SELECT limit_minor_units FROM budget_limits WHERE scope=?`, scope).Scan(&st.LimitMinorUnits)
	err := s.DB.QueryRowContext(ctx, `SELECT spent_minor_units, reserved_minor_units FROM budget_spend WHERE scope=?`, scope).Scan(&st.SpentMinorUnits, &st.ReservedMinorUnits)
	if err == sql.ErrNoRows {
		return st, nil
	}
	return st, err
}

func (s *Store) ReserveBudget(ctx context.Context, reservationID, scope string, amount int64) error {
	if amount < 0 {
		return fmt.Errorf("invalid amount")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Idempotent: if reservation already exists, treat as success.
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT status FROM budget_reservations WHERE id=?`, reservationID).Scan(&existing)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	var limit int64
	_ = tx.QueryRowContext(ctx, `SELECT limit_minor_units FROM budget_limits WHERE scope=?`, scope).Scan(&limit)
	var spent, reserved int64
	err = tx.QueryRowContext(ctx, `SELECT spent_minor_units, reserved_minor_units FROM budget_spend WHERE scope=?`, scope).Scan(&spent, &reserved)
	if err == sql.ErrNoRows {
		_, err = tx.ExecContext(ctx, `INSERT INTO budget_spend(scope, spent_minor_units, reserved_minor_units) VALUES(?,?,?)`, scope, 0, 0)
		if err != nil {
			return err
		}
		spent, reserved = 0, 0
	} else if err != nil {
		return err
	}
	if limit > 0 && spent+reserved+amount > limit {
		return fmt.Errorf("budget exceeded")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO budget_reservations(id, scope, amount_minor_units, status) VALUES(?,?,?, 'reserved')`, reservationID, scope, amount); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = reserved_minor_units + ?, updated_at=datetime('now') WHERE scope=?`, amount, scope); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SettleBudget(ctx context.Context, reservationID string, actual int64) error {
	if actual < 0 {
		return fmt.Errorf("invalid amount")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var scope, status string
	var amount int64
	err = tx.QueryRowContext(ctx, `SELECT scope, status, amount_minor_units FROM budget_reservations WHERE id=?`, reservationID).Scan(&scope, &status, &amount)
	if err != nil {
		return err
	}
	if status == "settled" {
		return nil // idempotent
	}
	if status != "reserved" {
		return fmt.Errorf("reservation not active")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_reservations SET status='settled', actual_minor_units=?, settled_at=datetime('now') WHERE id=?`, actual, reservationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = CASE WHEN reserved_minor_units >= ? THEN reserved_minor_units - ? ELSE 0 END, spent_minor_units = spent_minor_units + ?, updated_at=datetime('now') WHERE scope=?`, amount, amount, actual, scope); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ReleaseBudget(ctx context.Context, reservationID string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var scope, status string
	var amount int64
	err = tx.QueryRowContext(ctx, `SELECT scope, status, amount_minor_units FROM budget_reservations WHERE id=?`, reservationID).Scan(&scope, &status, &amount)
	if err != nil {
		return err
	}
	if status == "released" || status == "settled" {
		return nil
	}
	if status != "reserved" {
		return fmt.Errorf("reservation not active")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_reservations SET status='released', settled_at=datetime('now') WHERE id=?`, reservationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = CASE WHEN reserved_minor_units >= ? THEN reserved_minor_units - ? ELSE 0 END, updated_at=datetime('now') WHERE scope=?`, amount, amount, scope); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ReconcileBudgetReservations(ctx context.Context) (int64, error) {
	// Recompute reserved_minor_units from active reservations (crash recovery).
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT scope, COALESCE(SUM(amount_minor_units),0) FROM budget_reservations WHERE status='reserved' GROUP BY scope`)
	if err != nil {
		return 0, err
	}
	active := map[string]int64{}
	for rows.Next() {
		var scope string
		var sum int64
		if err := rows.Scan(&scope, &sum); err != nil {
			rows.Close()
			return 0, err
		}
		active[scope] = sum
	}
	rows.Close()
	var changed int64
	res, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units=0, updated_at=datetime('now') WHERE scope NOT IN (SELECT scope FROM budget_reservations WHERE status='reserved' GROUP BY scope) AND reserved_minor_units != 0`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	changed += n
	for scope, sum := range active {
		res, err := tx.ExecContext(ctx, `INSERT INTO budget_spend(scope, spent_minor_units, reserved_minor_units) VALUES(?,0,?) ON CONFLICT(scope) DO UPDATE SET reserved_minor_units=excluded.reserved_minor_units, updated_at=datetime('now') WHERE budget_spend.reserved_minor_units != excluded.reserved_minor_units`, scope, sum)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		changed += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return changed, nil
}

func (s *Store) ExpireBudgetReservations(ctx context.Context, olderThan time.Duration) (int64, error) {
	// Expire stale reservations (crash recovery / abandoned requests).
	cutoff := time.Now().UTC().Add(-olderThan).Format("2006-01-02 15:04:05")
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id, scope, amount_minor_units FROM budget_reservations WHERE status='reserved' AND created_at <= ?`, cutoff)
	if err != nil {
		return 0, err
	}
	type row struct {
		id, scope string
		amount    int64
	}
	var stale []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.scope, &r.amount); err != nil {
			rows.Close()
			return 0, err
		}
		stale = append(stale, r)
	}
	rows.Close()
	for _, r := range stale {
		if _, err := tx.ExecContext(ctx, `UPDATE budget_reservations SET status='expired', settled_at=datetime('now') WHERE id=? AND status='reserved'`, r.id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = CASE WHEN reserved_minor_units >= ? THEN reserved_minor_units - ? ELSE 0 END, updated_at=datetime('now') WHERE scope=?`, r.amount, r.amount, r.scope); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int64(len(stale)), nil
}

func (s *Store) CreateProviderCredential(ctx context.Context, c ProviderCredential) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO provider_credentials(id, project_id, provider, name, encrypted_value, key_version) VALUES(?,?,?,?,?,?)`,
		c.ID, c.ProjectID, c.Provider, c.Name, c.EncryptedValue, c.KeyVersion)
	return err
}

func (s *Store) ListProviderCredentials(ctx context.Context, projectID string) ([]ProviderCredential, error) {
	q := `SELECT id, project_id, provider, name, encrypted_value, key_version, created_at, updated_at, COALESCE(revoked_at,'') FROM provider_credentials`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProviderCredential
	for rows.Next() {
		var c ProviderCredential
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Provider, &c.Name, &c.EncryptedValue, &c.KeyVersion, &c.CreatedAt, &c.UpdatedAt, &c.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetProviderCredentialByID(ctx context.Context, id string) (ProviderCredential, error) {
	var c ProviderCredential
	err := s.DB.QueryRowContext(ctx, `SELECT id, project_id, provider, name, encrypted_value, key_version, created_at, updated_at, COALESCE(revoked_at,'') FROM provider_credentials WHERE id=?`, id).
		Scan(&c.ID, &c.ProjectID, &c.Provider, &c.Name, &c.EncryptedValue, &c.KeyVersion, &c.CreatedAt, &c.UpdatedAt, &c.RevokedAt)
	return c, err
}

func (s *Store) GetActiveProviderCredential(ctx context.Context, projectID, provider string) (ProviderCredential, error) {
	var c ProviderCredential
	err := s.DB.QueryRowContext(ctx, `SELECT id, project_id, provider, name, encrypted_value, key_version, created_at, updated_at, COALESCE(revoked_at,'') FROM provider_credentials WHERE project_id=? AND provider=? AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1`, projectID, provider).
		Scan(&c.ID, &c.ProjectID, &c.Provider, &c.Name, &c.EncryptedValue, &c.KeyVersion, &c.CreatedAt, &c.UpdatedAt, &c.RevokedAt)
	return c, err
}

func (s *Store) RevokeProviderCredential(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE provider_credentials SET revoked_at=datetime('now'), updated_at=datetime('now') WHERE id=? AND revoked_at IS NULL`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("credential not found or already revoked")
	}
	return nil
}

func (s *Store) RotateProviderCredential(ctx context.Context, id string, encryptedValue string, keyVersion string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE provider_credentials SET encrypted_value=?, key_version=?, updated_at=datetime('now') WHERE id=? AND revoked_at IS NULL`, encryptedValue, keyVersion, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("credential not found or already revoked")
	}
	return nil
}
