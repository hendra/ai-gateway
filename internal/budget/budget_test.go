package budget

import (
	"errors"
	"sync"
	"testing"
)

func TestReserveSettle(t *testing.T) {
	tr := New()
	tr.SetLimit("p1", 100)
	r, err := tr.Reserve("p1", 40)
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	st, _ := tr.State("p1")
	if st.ReservedMinorUnits != 40 || st.SpentMinorUnits != 0 {
		t.Fatalf("state=%+v", st)
	}
	if err := tr.Settle(r, 30); err != nil {
		t.Fatalf("settle: %v", err)
	}
	st, _ = tr.State("p1")
	if st.ReservedMinorUnits != 0 || st.SpentMinorUnits != 30 {
		t.Fatalf("state=%+v", st)
	}
}

func TestReserveExceedsBudget(t *testing.T) {
	tr := New()
	tr.SetLimit("p1", 100)
	if _, err := tr.Reserve("p1", 60); err != nil {
		t.Fatalf("reserve1: %v", err)
	}
	_, err := tr.Reserve("p1", 50)
	if !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("expected budget exceeded, got %v", err)
	}
}

func TestRelease(t *testing.T) {
	tr := New()
	tr.SetLimit("p1", 100)
	r, err := tr.Reserve("p1", 100)
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := tr.Release(r); err != nil {
		t.Fatalf("release: %v", err)
	}
	st, _ := tr.State("p1")
	if st.ReservedMinorUnits != 0 || st.SpentMinorUnits != 0 {
		t.Fatalf("state=%+v", st)
	}
	// can reserve again after release
	if _, err := tr.Reserve("p1", 100); err != nil {
		t.Fatalf("reserve after release: %v", err)
	}
}

func TestConcurrentReserveDoesNotExceedLimit(t *testing.T) {
	tr := New()
	tr.SetLimit("p1", 100)
	var wg sync.WaitGroup
	success := make(chan struct{}, 200)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := tr.Reserve("p1", 10)
			if err == nil {
				success <- struct{}{}
				_ = tr.Settle(r, 10)
			}
		}()
	}
	wg.Wait()
	close(success)
	n := 0
	for range success {
		n++
	}
	st, _ := tr.State("p1")
	if n > 10 {
		t.Fatalf("too many successful reservations: %d state=%+v", n, st)
	}
	if st.SpentMinorUnits != int64(n)*10 {
		t.Fatalf("spent mismatch: n=%d state=%+v", n, st)
	}
	if st.SpentMinorUnits > 100 {
		t.Fatalf("spent exceeded limit: %+v", st)
	}
}
