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
	if s.limiter == nil && s.rateLimiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// limit inference endpoints only
		if r.URL.Path != "/v1/chat/completions" && r.URL.Path != "/v1/embeddings" {
			next.ServeHTTP(w, r)
			return
		}
		key := "global"
		if pid, _ := r.Context().Value(authProjectIDKey).(string); pid != "" {
			key = "project:" + pid
		} else if kid, _ := r.Context().Value(authKeyIDKey).(string); kid != "" {
			key = "key:" + kid
		}

		if s.limiter != nil {
			res, err := s.limiter.Allow(r.Context(), key)
			if err != nil {
				s.log.Error("rate limiter error", "error", err)
				writeAPIError(w, http.StatusServiceUnavailable, "rate_limit_error", "rate limiter unavailable")
				return
			}
			if !res.Allowed {
				ra := int(time.Until(res.ResetAt).Seconds())
				if ra < 1 {
					ra = 1
				}
				w.Header().Set("Retry-After", fmtInt(ra))
				if !res.ResetAt.IsZero() {
					w.Header().Set("X-RateLimit-Reset", res.ResetAt.UTC().Format(time.RFC3339))
				}
				writeAPIError(w, http.StatusTooManyRequests, "rate_limit_error", "rate limit exceeded")
				return
			}
			release, cres, err := s.limiter.Acquire(r.Context(), key)
			if err != nil {
				s.log.Error("concurrency limiter error", "error", err)
				writeAPIError(w, http.StatusServiceUnavailable, "rate_limit_error", "concurrency limiter unavailable")
				return
			}
			if !cres.Allowed {
				ra := int(cres.RetryAfter.Seconds())
				if ra < 1 {
					ra = 1
				}
				w.Header().Set("Retry-After", fmtInt(ra))
				writeAPIError(w, http.StatusTooManyRequests, "rate_limit_error", "concurrency limit exceeded")
				return
			}
			if release != nil {
				defer func() { _ = release(r.Context()) }()
			}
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

func fmtInt(v int) string {
	if v < 0 {
		v = 0
	}
	// small int; avoid strconv import in this file
	buf := [20]byte{}
	i := len(buf)
	if v == 0 {
		i--
		buf[i] = '0'
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
