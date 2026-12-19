package configmgr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlanAndApplyAndRollback(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.yaml")
	hist := filepath.Join(dir, "history")
	if err := os.WriteFile(active, []byte("a: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	newCfg := filepath.Join(dir, "new.yaml")
	if err := os.WriteFile(newCfg, []byte("a: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err := Plan(active, newCfg)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan == "no changes\n" || plan == "" {
		t.Fatalf("expected diff, got %q", plan)
	}

	if _, err := Apply(newCfg, active, hist); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	b, _ := os.ReadFile(active)
	if string(b) != "a: 2\n" {
		t.Fatalf("active=%q", string(b))
	}

	if _, err := Rollback(active, hist); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	b, _ = os.ReadFile(active)
	if string(b) != "a: 1\n" {
		t.Fatalf("rolled back=%q", string(b))
	}
}
