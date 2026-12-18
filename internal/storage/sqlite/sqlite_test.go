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
