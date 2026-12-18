package resilience

import (
	"testing"
	"time"
)

func TestCircuitBreakerOpensAndHalfOpens(t *testing.T) {
	cb := NewCircuitBreaker(2, 1, 20*time.Millisecond)
	if !cb.Allow() {
		t.Fatal("closed breaker should allow")
	}
	cb.RecordFailure()
	if cb.State() != StateClosed {
		t.Fatalf("state=%s", cb.State())
	}
	cb.RecordFailure()
	if cb.State() != StateOpen {
		t.Fatalf("state=%s", cb.State())
	}
	if cb.Allow() {
		t.Fatal("open breaker should reject")
	}
	time.Sleep(25 * time.Millisecond)
	if !cb.Allow() {
		t.Fatal("half-open should allow probe")
	}
	cb.RecordSuccess()
	if cb.State() != StateClosed {
		t.Fatalf("state=%s", cb.State())
	}
}
