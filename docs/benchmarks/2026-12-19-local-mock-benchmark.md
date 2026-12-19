# Local mock benchmark (2026-12-19)

## Scope

Reproducible local smoke benchmark against the built-in mock provider. This measures gateway overhead only (no external network, no real LLM provider).

Not a production/provider latency claim.

## Environment

- Date: 2026-12-19
- OS/CPU: Linux amd64 host, Intel(R) Core(TM) i7-9700K CPU @ 3.60GHz
- Go: go1.27.5 linux/386 (CGO_ENABLED=0 for build/test on this host)
- Storage: SQLite (`/tmp`), standalone mode
- Provider: mock (deterministic local)

## Commands

```bash
bash scripts/benchmark.sh
```

Or manual smoke:

```bash
CGO_ENABLED=0 /usr/local/go/bin/go test ./internal/routing -run '^$' -bench . -benchmem -count=3
# start gateway with mock config, then loop curl /v1/chat/completions
```

## Results

### Go microbenchmark (routing)

```
goos: linux
goarch: 386
pkg: github.com/ai-gateway/ai-gateway/internal/routing
cpu: Intel(R) Core(TM) i7-9700K CPU @ 3.60GHz
BenchmarkResolve-8   6690072   178.6 ns/op   144 B/op   3 allocs/op
BenchmarkResolve-8   6727971   177.7 ns/op   144 B/op   3 allocs/op
BenchmarkResolve-8   6779499   177.5 ns/op   144 B/op   3 allocs/op
```

### Local HTTP smoke (mock provider)

```
requests=100 elapsed_ms=420 avg_ms=4
```

## Notes

- Single local process, no TLS, no external provider call.
- Numbers vary by machine/load; rerun with the script for fresh evidence.
- For real-provider latency/cost behavior, run integration benchmarks with configured credentials (not included).
