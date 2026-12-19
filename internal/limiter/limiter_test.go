package limiter

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestInMemoryRateLimit(t *testing.T) {
	l := NewInMemory(Config{RPM: 2, Window: time.Minute})
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		r, err := l.Allow(ctx, "p1")
		if err != nil || !r.Allowed {
			t.Fatalf("allow %d: err=%v res=%+v", i, err, r)
		}
	}
	r, err := l.Allow(ctx, "p1")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Allowed {
		t.Fatalf("expected limited: %+v", r)
	}
}

func TestInMemoryConcurrency(t *testing.T) {
	l := NewInMemory(Config{Concurrency: 1, Window: time.Minute})
	ctx := context.Background()
	rel, r, err := l.Acquire(ctx, "p1")
	if err != nil || !r.Allowed {
		t.Fatalf("acquire1: err=%v res=%+v", err, r)
	}
	_, r2, err := l.Acquire(ctx, "p1")
	if err != nil {
		t.Fatalf("acquire2 err: %v", err)
	}
	if r2.Allowed {
		t.Fatal("expected concurrency limit")
	}
	if err := rel(ctx); err != nil {
		t.Fatalf("release: %v", err)
	}
	rel2, r3, err := l.Acquire(ctx, "p1")
	if err != nil || !r3.Allowed {
		t.Fatalf("acquire3: err=%v res=%+v", err, r3)
	}
	_ = rel2(ctx)
}

func TestRedisLimiterIntegration(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR not set")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	prefix := "test:" + time.Now().Format("150405.000000000") + ":"
	l := NewRedis(rdb, Config{RPM: 2, Concurrency: 1, Window: time.Minute, KeyPrefix: prefix})

	// Rate limit
	for i := 0; i < 2; i++ {
		r, err := l.Allow(ctx, "k")
		if err != nil || !r.Allowed {
			t.Fatalf("allow %d: err=%v res=%+v", i, err, r)
		}
	}
	r, err := l.Allow(ctx, "k")
	if err != nil || r.Allowed {
		t.Fatalf("expected limited: err=%v res=%+v", err, r)
	}

	// Concurrency
	rel, r2, err := l.Acquire(ctx, "c")
	if err != nil || !r2.Allowed {
		t.Fatalf("acquire: err=%v res=%+v", err, r2)
	}
	_, r3, err := l.Acquire(ctx, "c")
	if err != nil || r3.Allowed {
		t.Fatalf("expected concurrency limited: err=%v res=%+v", err, r3)
	}
	if err := rel(ctx); err != nil {
		t.Fatalf("release: %v", err)
	}
	rel2, r4, err := l.Acquire(ctx, "c")
	if err != nil || !r4.Allowed {
		t.Fatalf("acquire after release: err=%v res=%+v", err, r4)
	}
	_ = rel2(ctx)
}
