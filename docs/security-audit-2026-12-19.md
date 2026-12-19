# Security and Spec Compliance Audit (2026-12-19)

Scope: local code/config review and executed tests in this environment. This is not a third-party penetration test.

## Evidence (executed)

- `CGO_ENABLED=0 /usr/local/go/bin/go vet ./...` passed.
- `CGO_ENABLED=0 /usr/local/go/bin/go test ./...` passed.
- `CGO_ENABLED=0 /usr/local/go/bin/go test -race ./...` not fully reliable on this host toolchain (linux/386 cgo broken); race-oriented confidence should come from CI linux/amd64 runner.
- `bash scripts/examples-smoke.sh` passed (local mock gateway, curl/python/node stdlib requests).
- `docker build -t ai-gateway:local-test .` passed (prior session evidence in execution status).
- `bash scripts/dashboard-e2e.sh` and `bash scripts/dashboard-e2e-interactive.sh` passed (prior session evidence).

## Security checks

### Authn/authz
- API auth supports static keys and DB-backed project keys (hashed). Admin endpoints require admin token or valid admin session.
- Usage/trace reads are scoped; global static keys denied for project-scoped reads when auth enabled.
- Project/model/provider policy checks exist in config and request path.

### Secrets
- Provider credentials are encrypted at rest (AES-256-GCM) with versioned master key; no plaintext return from admin API.
- Credential API responses contain metadata only.
- Logs avoid request bodies/prompts/Authorization values; logging middleware logs method/path/status/duration/request_id only.
- Config may contain secrets via env substitution; do not commit real secrets.

### SSRF / outbound
- Provider base URL validation blocks non-http(s), internal metadata hostnames, and private/link-local IP literals (with localhost allowance for local providers).
- Provider HTTP clients use netguard transport that resolves DNS and blocks private/loopback/link-local/multicast/unspecified targets unless loopback explicitly allowed for localhost base URL.
- Redirects are disabled (`ErrUseLastResponse`).

### Request limits / abuse controls
- Chat/embeddings handlers use `MaxBytesReader` (2 MiB).
- Admin JSON handlers use `LimitReader`.
- Rate/concurrency limiter exists (in-memory and Redis-backed modes).
- Budget reserve/settle prevents known overrun; unknown cost settles conservatively at reserve.

### Observability
- `/metrics` requires admin token/session when admin token is configured; localhost standalone without admin token remains open (documented tradeoff).
- OTEL spans avoid prompt/message/authorization attributes (tests assert absence).

## Findings / limitations

- No external dynamic security scan (DAST) or dependency vulnerability scan executed in this environment.
- DNS rebinding is mitigated by resolve-then-dial checks in netguard and redirect blocking; full integration coverage against a custom DNS server was not executed here.
- `go test -race` on linux/amd64 CI is required for stronger concurrency confidence.
- GoReleaser dry-run was not executed (goreleaser binary unavailable and `go run` blocked by local cgo toolchain issue); config YAML parse check passed.
- GitHub Actions workflow execution was not performed from this environment.
- Northflank deployment was not provisioned/validated on the platform (no credentials/resources).
- Marketing/docs sites are static builds; SEO claims should be validated with real deployment URLs and Search Console after publish.

## Spec compliance summary (high level)

- OpenAI-compatible chat/embeddings/models: implemented.
- Routing/fallback/retry/circuit breaker + explainable traces: implemented.
- Auth, project keys, budgets, usage, audit logs, encrypted credentials: implemented.
- Standalone SQLite mode: implemented/verified locally.
- Distributed Postgres/Redis support: implemented; env-gated integration verification previously recorded.
- Dashboard: functional React/Vite/Tailwind admin UI with smoke/e2e scripts.
- Observability: Prometheus metrics + OTEL trace wiring present; further production hardening recommended.
- Release/packaging artifacts: Dockerfile/compose/Goreleaser config/workflows present; platform execution pending.
