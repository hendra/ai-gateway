package postgres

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
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Store struct {
	DB *sql.DB
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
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
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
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
		err := s.DB.QueryRowContext(ctx, `SELECT version FROM schema_migrations WHERE version = $1`, version).Scan(&exists)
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, version); err != nil {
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

func tsString(t sql.NullTime) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format("2006-01-02 15:04:05")
}
func tsPtrString(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}
func parseTS(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if tt, err := time.Parse(layout, s); err == nil {
			return tt.UTC()
		}
		if tt, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return tt.UTC()
		}
	}
	return s
}
func nullIfEmpty(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

type UsageRecord = storage.UsageRecord

func (s *Store) RecordUsage(ctx context.Context, r UsageRecord) error {
	if r.Currency == "" {
		r.Currency = "USD"
	}
	cost := r.CostMinorUnits
	if !r.CostKnown {
		cost = 0
	} else if cost < 0 {
		cost = 0
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO usage_records (id, request_id, project_id, provider, model, prompt_tokens, completion_tokens, total_tokens, estimated_cost_minor_units, cost_known, currency, outcome, simulated)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		fmt.Sprintf("ur_%d", time.Now().UnixNano()), r.RequestID, r.ProjectID, r.Provider, r.Model,
		r.PromptTokens, r.CompletionTokens, r.TotalTokens, cost, r.CostKnown, r.Currency, r.Outcome, r.Simulated)
	return err
}

type TraceRecord = storage.TraceRecord

func (s *Store) RecordTrace(ctx context.Context, t TraceRecord) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO routing_traces (request_id, project_id, route, requested_model, provider, model, outcome, attempts_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT(request_id) DO UPDATE SET outcome=excluded.outcome, attempts_json=excluded.attempts_json, project_id=excluded.project_id`,
		t.RequestID, t.ProjectID, t.Route, t.RequestedModel, t.Provider, t.Model, t.Outcome, t.AttemptsJSON)
	return err
}

func (s *Store) GetTrace(ctx context.Context, requestID string) (TraceRecord, error) {
	var t TraceRecord
	err := s.DB.QueryRowContext(ctx, `SELECT request_id, COALESCE(project_id,''), route, requested_model, provider, model, outcome, attempts_json FROM routing_traces WHERE request_id = $1`, requestID).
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
		SELECT COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0),
			COALESCE(SUM(CASE WHEN cost_known THEN estimated_cost_minor_units ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN cost_known THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN NOT cost_known THEN 1 ELSE 0 END),0)
		FROM usage_records`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		q += ` WHERE project_id = $1`
		args = append(args, projectID)
	}
	err := s.DB.QueryRowContext(ctx, q, args...).Scan(&out.Requests, &out.PromptTokens, &out.CompletionTokens, &out.TotalTokens, &out.CostMinorUnits, &out.PricedRequests, &out.UnpricedRequests)
	return out, err
}

type UsageRecordRow = storage.UsageRecordRow

func (s *Store) ListUsageRecords(ctx context.Context, projectID string, limit int) ([]UsageRecordRow, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q := `SELECT request_id, COALESCE(project_id,''), provider, model, prompt_tokens, completion_tokens, total_tokens, estimated_cost_minor_units, cost_known, currency, outcome, simulated, created_at FROM usage_records`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		q += ` WHERE project_id = $1`
		args = append(args, projectID)
		q += ` ORDER BY created_at DESC LIMIT $2`
		args = append(args, limit)
	} else {
		q += ` ORDER BY created_at DESC LIMIT $1`
		args = append(args, limit)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageRecordRow
	for rows.Next() {
		var r UsageRecordRow
		var created time.Time
		if err := rows.Scan(&r.RequestID, &r.ProjectID, &r.Provider, &r.Model, &r.PromptTokens, &r.CompletionTokens, &r.TotalTokens, &r.CostMinorUnits, &r.CostKnown, &r.Currency, &r.Outcome, &r.Simulated, &created); err != nil {
			return nil, err
		}
		r.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
		out = append(out, r)
	}
	return out, rows.Err()
}

type APIKey = storage.APIKey

func (s *Store) CreateProject(ctx context.Context, id, name string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO projects(id,name) VALUES($1,$2) ON CONFLICT (id) DO NOTHING`, id, name)
	return err
}

func (s *Store) CreateAPIKey(ctx context.Context, k APIKey) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO api_keys(id,project_id,name,prefix,key_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, k.ID, k.ProjectID, k.Name, k.Prefix, k.KeyHash, parseTS(k.ExpiresAt))
	return err
}

func (s *Store) RevokeAPIKey(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE api_keys SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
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
	var created time.Time
	var revoked, expires sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,revoked_at,expires_at FROM api_keys WHERE id=$1`, id).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.KeyHash, &created, &revoked, &expires)
	if err != nil {
		return APIKey{}, err
	}
	k.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
	k.RevokedAt = tsString(revoked)
	k.ExpiresAt = tsString(expires)
	return k, nil
}

func (s *Store) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,revoked_at,expires_at FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		var created time.Time
		var revoked, expires sql.NullTime
		if err := rows.Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.KeyHash, &created, &revoked, &expires); err != nil {
			return nil, err
		}
		k.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
		k.RevokedAt = tsString(revoked)
		k.ExpiresAt = tsString(expires)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) LookupAPIKey(ctx context.Context, keyHash string) (APIKey, error) {
	var k APIKey
	var created time.Time
	var revoked, expires sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,revoked_at,expires_at FROM api_keys WHERE key_hash=$1`, keyHash).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.KeyHash, &created, &revoked, &expires)
	if err != nil {
		return APIKey{}, err
	}
	k.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
	k.RevokedAt = tsString(revoked)
	k.ExpiresAt = tsString(expires)
	return k, nil
}

func (s *Store) RotateAPIKey(ctx context.Context, oldID string, newKey APIKey) (APIKey, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return APIKey{}, fmt.Errorf("begin rotate: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var old APIKey
	var created time.Time
	var revoked, expires sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id,project_id,name,prefix,key_hash,created_at,revoked_at,expires_at FROM api_keys WHERE id=$1`, oldID).
		Scan(&old.ID, &old.ProjectID, &old.Name, &old.Prefix, &old.KeyHash, &created, &revoked, &expires)
	if err != nil {
		return APIKey{}, err
	}
	old.RevokedAt = tsString(revoked)
	if old.RevokedAt != "" {
		return APIKey{}, fmt.Errorf("api key already revoked")
	}
	res, err := tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, oldID)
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
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_keys(id,project_id,name,prefix,key_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, newKey.ID, newKey.ProjectID, newKey.Name, newKey.Prefix, newKey.KeyHash, parseTS(newKey.ExpiresAt)); err != nil {
		return APIKey{}, err
	}
	if err := tx.Commit(); err != nil {
		return APIKey{}, err
	}
	return newKey, nil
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
		var created time.Time
		if err := rows.Scan(&p.ID, &p.Name, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
		out = append(out, p)
	}
	return out, rows.Err()
}

type AuditLog = storage.AuditLog

func (s *Store) RecordAuditLog(ctx context.Context, a AuditLog) error {
	if a.Metadata == "" {
		a.Metadata = "{}"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO audit_logs (id, actor_type, actor_id, action, target_type, target_id, project_id, metadata_json) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		a.ID, a.ActorType, a.ActorID, a.Action, a.TargetType, a.TargetID, a.ProjectID, a.Metadata)
	return err
}

func (s *Store) ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, actor_type, actor_id, action, target_type, target_id, project_id, metadata_json, created_at FROM audit_logs ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditLog
	for rows.Next() {
		var a AuditLog
		var created time.Time
		if err := rows.Scan(&a.ID, &a.ActorType, &a.ActorID, &a.Action, &a.TargetType, &a.TargetID, &a.ProjectID, &a.Metadata, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
		out = append(out, a)
	}
	return out, rows.Err()
}

type BudgetState = storage.BudgetState
type ProviderCredential = storage.ProviderCredential

func (s *Store) UpsertBudgetLimit(ctx context.Context, scope string, limit int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO budget_limits(scope, limit_minor_units, updated_at) VALUES($1,$2,now()) ON CONFLICT(scope) DO UPDATE SET limit_minor_units=excluded.limit_minor_units, updated_at=now()`, scope, limit)
	return err
}

func (s *Store) GetBudgetState(ctx context.Context, scope string) (BudgetState, error) {
	var st BudgetState
	st.Scope = scope
	_ = s.DB.QueryRowContext(ctx, `SELECT limit_minor_units FROM budget_limits WHERE scope=$1`, scope).Scan(&st.LimitMinorUnits)
	err := s.DB.QueryRowContext(ctx, `SELECT spent_minor_units, reserved_minor_units FROM budget_spend WHERE scope=$1`, scope).Scan(&st.SpentMinorUnits, &st.ReservedMinorUnits)
	if err == sql.ErrNoRows {
		return st, nil
	}
	return st, err
}

func (s *Store) ReserveBudget(ctx context.Context, reservationID, scope string, amount int64) error {
	if amount < 0 {
		return fmt.Errorf("amount must be non-negative")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists string
	err = tx.QueryRowContext(ctx, `SELECT status FROM budget_reservations WHERE id=$1`, reservationID).Scan(&exists)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	var limit int64
	limitConfigured := false
	if err := tx.QueryRowContext(ctx, `SELECT limit_minor_units FROM budget_limits WHERE scope=$1`, scope).Scan(&limit); err != nil {
		if err != sql.ErrNoRows {
			return err
		}
		// No limit configured for this scope: allow reservation without limit enforcement.
		limit = 0
	} else {
		limitConfigured = true
	}
	var spent, reserved int64
	err = tx.QueryRowContext(ctx, `SELECT spent_minor_units, reserved_minor_units FROM budget_spend WHERE scope=$1 FOR UPDATE`, scope).Scan(&spent, &reserved)
	if err == sql.ErrNoRows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO budget_spend(scope, spent_minor_units, reserved_minor_units) VALUES($1,0,0)`, scope); err != nil {
			return err
		}
		spent, reserved = 0, 0
	} else if err != nil {
		return err
	}
	_ = limitConfigured // limit 0 means unlimited/unconfigured; enforcement only when > 0
	if limit > 0 && spent+reserved+amount > limit {
		return fmt.Errorf("budget exceeded for scope %s", scope)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO budget_reservations(id, scope, amount_minor_units, status) VALUES($1,$2,$3,'reserved')`, reservationID, scope, amount); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = reserved_minor_units + $2, updated_at=now() WHERE scope=$1`, scope, amount); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SettleBudget(ctx context.Context, reservationID string, actual int64) error {
	if actual < 0 {
		actual = 0
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var scope, status string
	var reservedAmt int64
	err = tx.QueryRowContext(ctx, `SELECT scope, status, amount_minor_units FROM budget_reservations WHERE id=$1 FOR UPDATE`, reservationID).Scan(&scope, &status, &reservedAmt)
	if err != nil {
		return err
	}
	if status == "settled" {
		return nil
	}
	if status != "reserved" {
		return fmt.Errorf("reservation not active: %s", status)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_reservations SET status='settled', actual_minor_units=$2, settled_at=now() WHERE id=$1`, reservationID, actual); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO budget_spend(scope, spent_minor_units, reserved_minor_units) VALUES($1,0,0) ON CONFLICT(scope) DO NOTHING`, scope); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = GREATEST(reserved_minor_units - $2, 0), spent_minor_units = spent_minor_units + $3, updated_at=now() WHERE scope=$1`, scope, reservedAmt, actual); err != nil {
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
	var reservedAmt int64
	err = tx.QueryRowContext(ctx, `SELECT scope, status, amount_minor_units FROM budget_reservations WHERE id=$1 FOR UPDATE`, reservationID).Scan(&scope, &status, &reservedAmt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	if status != "reserved" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_reservations SET status='released', settled_at=now() WHERE id=$1`, reservationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units = GREATEST(reserved_minor_units - $2, 0), updated_at=now() WHERE scope=$1`, scope, reservedAmt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ReconcileBudgetReservations(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE budget_spend bs SET
			reserved_minor_units = COALESCE(r.sum_reserved, 0),
			updated_at = now()
		FROM (
			SELECT scope, COALESCE(SUM(CASE WHEN status='reserved' THEN amount_minor_units ELSE 0 END),0) AS sum_reserved
			FROM budget_reservations GROUP BY scope
		) r WHERE bs.scope = r.scope AND bs.reserved_minor_units <> r.sum_reserved`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) ExpireBudgetReservations(ctx context.Context, olderThan time.Duration) (int64, error) {
	if olderThan <= 0 {
		olderThan = 10 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-olderThan)
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM budget_reservations WHERE status='reserved' AND created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var n int64
	for _, id := range ids {
		if err := s.ReleaseBudget(ctx, id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Store) CreateProviderCredential(ctx context.Context, c ProviderCredential) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO provider_credentials(id, project_id, provider, name, encrypted_value, key_version) VALUES($1,$2,$3,$4,$5,$6)`,
		c.ID, c.ProjectID, c.Provider, c.Name, c.EncryptedValue, c.KeyVersion)
	return err
}

func (s *Store) ListProviderCredentials(ctx context.Context, projectID string) ([]ProviderCredential, error) {
	q := `SELECT id, project_id, provider, name, encrypted_value, key_version, created_at, updated_at, revoked_at FROM provider_credentials`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		q += ` WHERE project_id = $1`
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
		var created, updated time.Time
		var revoked sql.NullTime
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Provider, &c.Name, &c.EncryptedValue, &c.KeyVersion, &created, &updated, &revoked); err != nil {
			return nil, err
		}
		c.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
		c.UpdatedAt = updated.UTC().Format("2006-01-02 15:04:05")
		c.RevokedAt = tsString(revoked)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetProviderCredentialByID(ctx context.Context, id string) (ProviderCredential, error) {
	var c ProviderCredential
	var created, updated time.Time
	var revoked sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT id, project_id, provider, name, encrypted_value, key_version, created_at, updated_at, revoked_at FROM provider_credentials WHERE id=$1`, id).
		Scan(&c.ID, &c.ProjectID, &c.Provider, &c.Name, &c.EncryptedValue, &c.KeyVersion, &created, &updated, &revoked)
	if err != nil {
		return ProviderCredential{}, err
	}
	c.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
	c.UpdatedAt = updated.UTC().Format("2006-01-02 15:04:05")
	c.RevokedAt = tsString(revoked)
	return c, nil
}

func (s *Store) GetActiveProviderCredential(ctx context.Context, projectID, provider string) (ProviderCredential, error) {
	var c ProviderCredential
	var created, updated time.Time
	var revoked sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT id, project_id, provider, name, encrypted_value, key_version, created_at, updated_at, revoked_at FROM provider_credentials WHERE project_id=$1 AND provider=$2 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1`, projectID, provider).
		Scan(&c.ID, &c.ProjectID, &c.Provider, &c.Name, &c.EncryptedValue, &c.KeyVersion, &created, &updated, &revoked)
	if err != nil {
		return ProviderCredential{}, err
	}
	c.CreatedAt = created.UTC().Format("2006-01-02 15:04:05")
	c.UpdatedAt = updated.UTC().Format("2006-01-02 15:04:05")
	c.RevokedAt = tsString(revoked)
	return c, nil
}

func (s *Store) RevokeProviderCredential(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE provider_credentials SET revoked_at=now(), updated_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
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
	res, err := s.DB.ExecContext(ctx, `UPDATE provider_credentials SET encrypted_value=$1, key_version=$2, updated_at=now() WHERE id=$3 AND revoked_at IS NULL`, encryptedValue, keyVersion, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("credential not found or already revoked")
	}
	return nil
}
