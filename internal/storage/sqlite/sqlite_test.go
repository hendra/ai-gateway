package sqlite

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenAndMigrate(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()

	var name string
	if err := s.DB.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name='usage_records'`).Scan(&name); err != nil {
		t.Fatalf("usage_records table missing: %v", err)
	}

	// idempotent reopen
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(dsn)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	_ = s2.Close()
}

func TestUsageRecordCostKnown(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()

	ctx := t.Context()
	if err := s.RecordUsage(ctx, UsageRecord{RequestID: "r1", Provider: "p", Model: "m", PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30, CostMinorUnits: 99, CostKnown: false, Currency: "USD", Outcome: "success"}); err != nil {
		t.Fatalf("RecordUsage unknown: %v", err)
	}
	if err := s.RecordUsage(ctx, UsageRecord{RequestID: "r2", Provider: "p", Model: "m", PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30, CostMinorUnits: 7, CostKnown: true, Currency: "USD", Outcome: "success"}); err != nil {
		t.Fatalf("RecordUsage known: %v", err)
	}

	rows, err := s.ListUsageRecords(ctx, "", 10)
	if err != nil {
		t.Fatalf("ListUsageRecords: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len=%d", len(rows))
	}
	byID := map[string]UsageRecordRow{}
	for _, r := range rows {
		byID[r.RequestID] = r
	}
	r1 := byID["r1"]
	r2 := byID["r2"]
	if r1.RequestID == "" || r2.RequestID == "" {
		t.Fatalf("missing rows: %+v", byID)
	}
	if r1.CostKnown || r1.CostMinorUnits != 0 {
		t.Fatalf("r1 unknown should be stored as unknown/0: %+v", r1)
	}
	if !r2.CostKnown || r2.CostMinorUnits != 7 {
		t.Fatalf("r2 known cost mismatch: %+v", r2)
	}

	sum, err := s.UsageSummary(ctx)
	if err != nil {
		t.Fatalf("UsageSummary: %v", err)
	}
	if sum.Requests != 2 || sum.PricedRequests != 1 || sum.UnpricedRequests != 1 {
		t.Fatalf("summary=%+v", sum)
	}
	if sum.CostMinorUnits != 7 {
		t.Fatalf("summary cost should sum known only: %+v", sum)
	}
}

func TestAPIKeyExpiryPersisted(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	if err := s.CreateProject(ctx, "p1", "p1"); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := s.CreateAPIKey(ctx, APIKey{ID: "k1", ProjectID: "p1", Name: "n", Prefix: "pref", KeyHash: "hash1", ExpiresAt: "2099-01-01 00:00:00"}); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	got, err := s.LookupAPIKey(ctx, "hash1")
	if err != nil {
		t.Fatalf("LookupAPIKey: %v", err)
	}
	if got.ExpiresAt != "2099-01-01 00:00:00" {
		t.Fatalf("expires_at=%q", got.ExpiresAt)
	}
}

func TestBudgetReserveSettleIdempotent(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	if err := s.UpsertBudgetLimit(ctx, "project:p1", 100); err != nil {
		t.Fatalf("UpsertBudgetLimit: %v", err)
	}
	if err := s.ReserveBudget(ctx, "r1", "project:p1", 40); err != nil {
		t.Fatalf("ReserveBudget: %v", err)
	}
	if err := s.SettleBudget(ctx, "r1", 30); err != nil {
		t.Fatalf("SettleBudget: %v", err)
	}
	// idempotent
	if err := s.SettleBudget(ctx, "r1", 30); err != nil {
		t.Fatalf("SettleBudget idempotent: %v", err)
	}
	st, err := s.GetBudgetState(ctx, "project:p1")
	if err != nil {
		t.Fatalf("GetBudgetState: %v", err)
	}
	if st.SpentMinorUnits != 30 || st.ReservedMinorUnits != 0 {
		t.Fatalf("state=%+v", st)
	}
}

func TestBudgetReservationExpirySweep(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	if err := s.UpsertBudgetLimit(ctx, "project:p1", 100); err != nil {
		t.Fatalf("UpsertBudgetLimit: %v", err)
	}
	if err := s.ReserveBudget(ctx, "r1", "project:p1", 40); err != nil {
		t.Fatalf("ReserveBudget: %v", err)
	}
	n, err := s.ExpireBudgetReservations(ctx, -1*time.Second) // cutoff in future => expire all reserved
	if err != nil {
		t.Fatalf("ExpireBudgetReservations: %v", err)
	}
	if n != 1 {
		t.Fatalf("expired=%d", n)
	}
	st, err := s.GetBudgetState(ctx, "project:p1")
	if err != nil {
		t.Fatalf("GetBudgetState: %v", err)
	}
	if st.ReservedMinorUnits != 0 || st.SpentMinorUnits != 0 {
		t.Fatalf("state=%+v", st)
	}
}

func TestBudgetReconcileReservations(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	if err := s.UpsertBudgetLimit(ctx, "project:p1", 100); err != nil {
		t.Fatalf("UpsertBudgetLimit: %v", err)
	}
	if err := s.ReserveBudget(ctx, "r1", "project:p1", 40); err != nil {
		t.Fatalf("ReserveBudget: %v", err)
	}
	// simulate drift
	if _, err := s.DB.ExecContext(ctx, `UPDATE budget_spend SET reserved_minor_units=999 WHERE scope='project:p1'`); err != nil {
		t.Fatalf("drift: %v", err)
	}
	if _, err := s.ReconcileBudgetReservations(ctx); err != nil {
		t.Fatalf("ReconcileBudgetReservations: %v", err)
	}
	st, err := s.GetBudgetState(ctx, "project:p1")
	if err != nil {
		t.Fatalf("GetBudgetState: %v", err)
	}
	if st.ReservedMinorUnits != 40 {
		t.Fatalf("state=%+v", st)
	}
}

func TestRotateAPIKeyRevokesOldAndCreatesNew(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	if err := s.CreateProject(ctx, "p1", "p1"); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := s.CreateAPIKey(ctx, APIKey{ID: "k_old", ProjectID: "p1", Name: "main", Prefix: "pref_old", KeyHash: "hash_old"}); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	nk, err := s.RotateAPIKey(ctx, "k_old", APIKey{ID: "k_new", Prefix: "pref_new", KeyHash: "hash_new", ExpiresAt: "2099-01-01 00:00:00"})
	if err != nil {
		t.Fatalf("RotateAPIKey: %v", err)
	}
	if nk.ProjectID != "p1" || nk.Name != "main" || nk.ID != "k_new" {
		t.Fatalf("unexpected new key: %+v", nk)
	}
	old, err := s.GetAPIKeyByID(ctx, "k_old")
	if err != nil {
		t.Fatalf("GetAPIKeyByID old: %v", err)
	}
	if strings.TrimSpace(old.RevokedAt) == "" {
		t.Fatalf("expected old key revoked, got %+v", old)
	}
	got, err := s.LookupAPIKey(ctx, "hash_new")
	if err != nil {
		t.Fatalf("LookupAPIKey new: %v", err)
	}
	if got.ID != "k_new" || got.RevokedAt != "" {
		t.Fatalf("new key not active: %+v", got)
	}
	if _, err := s.LookupAPIKey(ctx, "hash_old"); err != nil {
		t.Fatalf("LookupAPIKey old hash should still exist row: %v", err)
	}
	// rotating revoked key should fail
	if _, err := s.RotateAPIKey(ctx, "k_old", APIKey{ID: "k_new2", Prefix: "p", KeyHash: "hash_new2"}); err == nil {
		t.Fatal("expected error rotating revoked key")
	}
}
