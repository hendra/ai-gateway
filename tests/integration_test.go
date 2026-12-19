package tests

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/limiter"
	"github.com/ai-gateway/ai-gateway/internal/storage/postgres"
	"github.com/ai-gateway/ai-gateway/internal/storage/sqlite"
	"github.com/redis/go-redis/v9"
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
	store, err := postgres.Open(dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.CreateProject(ctx, "p1", "Project 1"); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if err := store.RecordUsage(ctx, postgres.UsageRecord{RequestID: "r1", ProjectID: "p1", Provider: "p", Model: "m", Outcome: "success", CostKnown: true, CostMinorUnits: 12, Currency: "USD"}); err != nil {
		t.Fatalf("record usage: %v", err)
	}
	sum, err := store.UsageSummary(ctx)
	if err != nil {
		t.Fatalf("usage summary: %v", err)
	}
	if sum.Requests < 1 || sum.CostMinorUnits < 12 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}

func TestRedisIntegration(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR not set")
	}
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping redis: %v", err)
	}
	defer func() { _ = rdb.Close() }()

	prefix := fmt.Sprintf("it:%d:", time.Now().UnixNano())
	// Two limiter instances simulate two gateway instances sharing Redis.
	l1 := limiter.NewRedis(rdb, limiter.Config{RPM: 5, Concurrency: 1, Window: time.Minute, KeyPrefix: prefix})
	l2 := limiter.NewRedis(rdb, limiter.Config{RPM: 5, Concurrency: 1, Window: time.Minute, KeyPrefix: prefix})

	// Rate limit is enforced across instances.
	allowed := 0
	for i := 0; i < 5; i++ {
		inst := l1
		if i%2 == 1 {
			inst = l2
		}
		res, err := inst.Allow(ctx, "proj:demo")
		if err != nil {
			t.Fatalf("allow %d: %v", i, err)
		}
		if res.Allowed {
			allowed++
		}
	}
	if allowed != 5 {
		t.Fatalf("expected first 5 requests allowed across instances, got %d", allowed)
	}
	res, err := l1.Allow(ctx, "proj:demo")
	if err != nil {
		t.Fatalf("allow over limit: %v", err)
	}
	if res.Allowed {
		t.Fatalf("expected 6th request to be rate limited across instances, got %+v", res)
	}

	// Concurrency is enforced across instances.
	release, cRes, err := l1.Acquire(ctx, "proj:conc")
	if err != nil || !cRes.Allowed {
		t.Fatalf("acquire l1: err=%v res=%+v", err, cRes)
	}
	_, cRes2, err := l2.Acquire(ctx, "proj:conc")
	if err != nil {
		t.Fatalf("acquire l2 err: %v", err)
	}
	if cRes2.Allowed {
		t.Fatalf("expected concurrency limit across instances, got %+v", cRes2)
	}
	if err := release(ctx); err != nil {
		t.Fatalf("release: %v", err)
	}
	release2, cRes3, err := l2.Acquire(ctx, "proj:conc")
	if err != nil || !cRes3.Allowed {
		t.Fatalf("acquire after release across instances: err=%v res=%+v", err, cRes3)
	}
	_ = release2(ctx)
}
