package tests

import (
	"context"
	"os"
	"testing"

	"github.com/ai-gateway/ai-gateway/internal/storage/sqlite"
)

func TestSQLiteIntegration(t *testing.T) {
	dsn := t.TempDir() + "/it.db"
	store, err := sqlite.Open(dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer store.Close()
	if err := store.RecordUsage(context.Background(), sqlite.UsageRecord{RequestID: "r1", Provider: "p", Model: "m", Outcome: "success"}); err != nil {
		t.Fatalf("record usage: %v", err)
	}
}

func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	t.Skip("postgres storage adapter not implemented in this build")
}

func TestRedisIntegration(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR not set")
	}
	t.Skip("redis coordination adapter not implemented in this build")
}
