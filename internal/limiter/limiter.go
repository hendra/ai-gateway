package limiter

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrRateLimited = errors.New("rate limit exceeded")
var ErrConcurrencyLimited = errors.New("concurrency limit exceeded")

type Result struct {
	Allowed    bool
	Limit      int
	Remaining  int
	ResetAt    time.Time
	RetryAfter time.Duration
}

type Limiter interface {
	Allow(ctx context.Context, key string) (Result, error)
	Acquire(ctx context.Context, key string) (ReleaseFunc, Result, error)
}

type ReleaseFunc func(context.Context) error

type Config struct {
	RPM            int
	Concurrency    int
	Window         time.Duration
	AcquireTimeout time.Duration
	KeyPrefix      string
}

// InMemory is a single-process limiter (standalone mode).
type InMemory struct {
	mu          sync.Mutex
	cfg         Config
	windows     map[string]*windowState
	concurrency map[string]int
}

type windowState struct {
	count   int
	resetAt time.Time
}

func NewInMemory(cfg Config) *InMemory {
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}
	if cfg.KeyPrefix == "" {
		cfg.KeyPrefix = "aigw:"
	}
	return &InMemory{cfg: cfg, windows: map[string]*windowState{}, concurrency: map[string]int{}}
}

func (l *InMemory) Allow(_ context.Context, key string) (Result, error) {
	if l == nil || l.cfg.RPM <= 0 {
		return Result{Allowed: true}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	st := l.windows[key]
	if st == nil || now.After(st.resetAt) {
		st = &windowState{resetAt: now.Add(l.cfg.Window)}
		l.windows[key] = st
	}
	if st.count >= l.cfg.RPM {
		return Result{Allowed: false, Limit: l.cfg.RPM, Remaining: 0, ResetAt: st.resetAt, RetryAfter: time.Until(st.resetAt)}, nil
	}
	st.count++
	rem := l.cfg.RPM - st.count
	if rem < 0 {
		rem = 0
	}
	return Result{Allowed: true, Limit: l.cfg.RPM, Remaining: rem, ResetAt: st.resetAt}, nil
}

func (l *InMemory) Acquire(_ context.Context, key string) (ReleaseFunc, Result, error) {
	if l == nil || l.cfg.Concurrency <= 0 {
		return func(context.Context) error { return nil }, Result{Allowed: true}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cur := l.concurrency[key]
	if cur >= l.cfg.Concurrency {
		return nil, Result{Allowed: false, Limit: l.cfg.Concurrency, Remaining: 0, RetryAfter: 100 * time.Millisecond}, nil
	}
	l.concurrency[key] = cur + 1
	var once sync.Once
	release := func(context.Context) error {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.concurrency[key] > 0 {
				l.concurrency[key]--
			}
		})
		return nil
	}
	return release, Result{Allowed: true, Limit: l.cfg.Concurrency, Remaining: l.cfg.Concurrency - (cur + 1)}, nil
}

// Redis is a distributed limiter (distributed mode).
type Redis struct {
	cfg Config
	rdb redis.UniversalClient
}

func NewRedis(rdb redis.UniversalClient, cfg Config) *Redis {
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}
	if cfg.KeyPrefix == "" {
		cfg.KeyPrefix = "aigw:"
	}
	return &Redis{cfg: cfg, rdb: rdb}
}

func (l *Redis) Allow(ctx context.Context, key string) (Result, error) {
	if l == nil || l.cfg.RPM <= 0 {
		return Result{Allowed: true}, nil
	}
	now := time.Now().UTC()
	windowStart := now.Truncate(l.cfg.Window)
	resetAt := windowStart.Add(l.cfg.Window)
	rk := fmt.Sprintf("%srl:%s:%d", l.cfg.KeyPrefix, key, windowStart.Unix())
	// Atomic increment + expiry.
	pipe := l.rdb.TxPipeline()
	incr := pipe.Incr(ctx, rk)
	pipe.PExpire(ctx, rk, l.cfg.Window+5*time.Second)
	_, err := pipe.Exec(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("redis rate limit: %w", err)
	}
	n := int(incr.Val())
	if n > l.cfg.RPM {
		return Result{Allowed: false, Limit: l.cfg.RPM, Remaining: 0, ResetAt: resetAt, RetryAfter: time.Until(resetAt)}, nil
	}
	rem := l.cfg.RPM - n
	if rem < 0 {
		rem = 0
	}
	return Result{Allowed: true, Limit: l.cfg.RPM, Remaining: rem, ResetAt: resetAt}, nil
}

// Acquire uses a Redis counter with TTL as a best-effort distributed concurrency semaphore.
// Callers MUST release. TTL prevents permanent leaks if a process crashes.
func (l *Redis) Acquire(ctx context.Context, key string) (ReleaseFunc, Result, error) {
	if l == nil || l.cfg.Concurrency <= 0 {
		return func(context.Context) error { return nil }, Result{Allowed: true}, nil
	}
	rk := fmt.Sprintf("%scc:%s", l.cfg.KeyPrefix, key)
	ttl := l.cfg.Window
	if ttl < 30*time.Second {
		ttl = 2 * time.Minute
	}
	// Lua: increment if under limit, set TTL.
	script := redis.NewScript(`
local cur = redis.call('INCR', KEYS[1])
if cur == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[2]) end
if cur > tonumber(ARGV[1]) then
  redis.call('DECR', KEYS[1])
  return {0, cur-1}
end
return {1, cur}
`)
	res, err := script.Run(ctx, l.rdb, []string{rk}, l.cfg.Concurrency, ttl.Milliseconds()).Int64Slice()
	if err != nil {
		return nil, Result{}, fmt.Errorf("redis concurrency acquire: %w", err)
	}
	allowed := len(res) > 0 && res[0] == 1
	cur := 0
	if len(res) > 1 {
		cur = int(res[1])
	}
	if !allowed {
		return nil, Result{Allowed: false, Limit: l.cfg.Concurrency, Remaining: 0, RetryAfter: 100 * time.Millisecond}, nil
	}
	token := strconv.FormatInt(time.Now().UnixNano(), 10) // for logging/debug only
	_ = token
	var once sync.Once
	release := func(ctx context.Context) error {
		var rerr error
		once.Do(func() {
			dec := redis.NewScript(`
local cur = redis.call('DECR', KEYS[1])
if cur < 0 then redis.call('SET', KEYS[1], 0, 'PX', ARGV[1]) end
return cur
`)
			_, rerr = dec.Run(ctx, l.rdb, []string{rk}, ttl.Milliseconds()).Result()
		})
		return rerr
	}
	rem := l.cfg.Concurrency - cur
	if rem < 0 {
		rem = 0
	}
	return release, Result{Allowed: true, Limit: l.cfg.Concurrency, Remaining: rem}, nil
}
