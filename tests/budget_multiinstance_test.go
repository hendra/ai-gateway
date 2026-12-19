package tests

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/storage/postgres"
)

func TestPostgresMultiInstanceBudgetAtomicity(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	s1, err := postgres.Open(dsn)
	if err != nil {
		t.Fatalf("open store1: %v", err)
	}
	defer s1.Close()
	s2, err := postgres.Open(dsn)
	if err != nil {
		t.Fatalf("open store2: %v", err)
	}
	defer s2.Close()

	scope := fmt.Sprintf("project:multi_%d", time.Now().UnixNano())
	limit := int64(100)
	perReq := int64(10)
	if err := s1.UpsertBudgetLimit(ctx, scope, limit); err != nil {
		t.Fatalf("upsert limit: %v", err)
	}

	const workers = 40
	var okCount atomic.Int64
	var failCount atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			store := s1
			if i%2 == 0 {
				store = s2
			}
			id := fmt.Sprintf("res_%s_%d", scope, i)
			err := store.ReserveBudget(ctx, id, scope, perReq)
			if err == nil {
				okCount.Add(1)
				// settle half, release none; keep some reserved to stress accounting
				if i%4 == 0 {
					if err := store.SettleBudget(ctx, id, perReq); err != nil {
						t.Errorf("settle: %v", err)
					}
				}
				return
			}
			// budget exceeded is expected
			failCount.Add(1)
		}()
	}
	wg.Wait()

	successes := okCount.Load()
	if successes*perReq > limit {
		t.Fatalf("over-spend: successes=%d perReq=%d limit=%d", successes, perReq, limit)
	}
	// At least limit/perReq should succeed.
	if successes < limit/perReq {
		t.Fatalf("too few successes: got=%d want at least %d (failures=%d)", successes, limit/perReq, failCount.Load())
	}

	st, err := s1.GetBudgetState(ctx, scope)
	if err != nil {
		t.Fatalf("get state: %v", err)
	}
	if st.SpentMinorUnits+st.ReservedMinorUnits > limit {
		t.Fatalf("state exceeds limit: %+v", st)
	}
	if st.SpentMinorUnits < 0 || st.ReservedMinorUnits < 0 {
		t.Fatalf("negative state: %+v", st)
	}
	// All successes accounted as spent or reserved.
	accounted := st.SpentMinorUnits + st.ReservedMinorUnits
	if accounted != successes*perReq {
		t.Fatalf("accounting mismatch: state=%+v successes=%d", st, successes)
	}
}
