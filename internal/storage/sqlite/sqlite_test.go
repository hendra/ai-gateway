package sqlite

import (
	"path/filepath"
	"testing"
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
