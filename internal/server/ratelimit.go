package server

import (
	"net/http"
	"sync"
	"time"
)

type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	count   int
	resetAt time.Time
}

func newRateLimiter(rpm int) *rateLimiter {
	if rpm <= 0 {
		return nil
	}
	return &rateLimiter{limit: rpm, window: time.Minute, resetAt: time.Now().Add(time.Minute)}
}

func (rl *rateLimiter) allow() (bool, time.Time) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	if now.After(rl.resetAt) {
		rl.resetAt = now.Add(rl.window)
		rl.count = 0
	}
	if rl.count >= rl.limit {
		return false, rl.resetAt
	}
	rl.count++
	return true, rl.resetAt
}

func (s *Server) withRateLimit(next http.Handler) http.Handler {
	if s.rateLimiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// limit inference endpoints only
		if r.URL.Path != "/v1/chat/completions" && r.URL.Path != "/v1/embeddings" {
			next.ServeHTTP(w, r)
			return
		}
		ok, resetAt := s.rateLimiter.allow()
		if !ok {
			w.Header().Set("Retry-After", "60")
			w.Header().Set("X-RateLimit-Reset", resetAt.UTC().Format(time.RFC3339))
			writeAPIError(w, http.StatusTooManyRequests, "rate_limit_error", "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}
