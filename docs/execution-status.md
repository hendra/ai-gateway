# Execution Status

Last updated: 2026-12-19 (session)
Branch: `main`
HEAD: `0b25a79` (local) / pushed to `origin/main` through `1bc5b8e`+ later commits; verify with `git log --oneline -5`

## Verification baseline (last run)

- Environment: `/usr/local/go/bin/go` `go1.27.5 linux/386`; host cgo headers broken for 32-bit, so verification uses `CGO_ENABLED=0`.
- `CGO_ENABLED=0 /usr/local/go/bin/go fmt ./...` ok
- `CGO_ENABLED=0 /usr/local/go/bin/go vet ./...` clean
- `CGO_ENABLED=0 /usr/local/go/bin/go test ./...` ok
- Runtime smoke previously verified: init/start, `/healthz`, chat JSON, SSE stream.

## Completed / verified (current)

- Phase 0 docs: AGENTS.md, architecture, competitive analysis, threat model, roadmap, implementation plan, release checklist, ADR-0001..0005.
- Phase 1 foundation: Go CLI (`init/start/version/config validate/config export/doctor`), YAML config+env+validation, OpenAI-compatible API (`/v1/chat/completions` JSON+SSE, `/v1/embeddings`, `/v1/models`), `/healthz`, `/readyz`, mock provider, OpenAI-compatible upstream adapter, SQLite init+migrations, Docker dev workflow, README.
- Phase 2 partial: route resolution (priority/round_robin/weighted), fallback on retryable errors, bounded retry+backoff for chat, retry classification, in-memory per-provider circuit breaker, explainability headers.
- Simulator partial: mock scenarios (`success/rate_limited/server_error/timeout/interrupted_stream`) + latency.
- Phase 3 partial: static bearer auth for `/v1/*`, global in-memory RPM rate limit, best-effort usage recording to SQLite, trace persistence + `GET /v1/traces/{id}`, `GET /v1/usage/summary`, basic Prometheus `/metrics`, SQLite virtual API key create/list/revoke CLI.

## Implemented but needs hardening

- OpenAI adapter: basic; needs better timeout/usage/error normalization and contract tests.
- Routing: no health-aware/latency/cost/capability-aware selection yet; trace persisted but not rich.
- Auth: static config keys + SQLite-hashed key lookup supported at runtime (revoked keys rejected); full project/key lifecycle API and admin sessions still pending.
- Usage: non-stream best-effort only; no project/key attribution from auth, no pricing/budgets/reservations.
- Rate limit: global in-memory RPM only; no per-project/key/provider/token/concurrency limits.
- Metrics: basic counters only.

## Not implemented (major)

- Full admin auth/sessions, project CRUD API, key lifecycle API, encrypted provider creds, project isolation enforcement.
- Budget reserve/settle/reconcile, pricing registry, usage export.
- Anthropic/Gemini/Ollama adapters; capability matrix; contract tests.
- Rich request inspector data model/API.
- Embedded React dashboard.
- Config plan/apply/diff/rollback/atomic activation/version history.
- Postgres/Redis distributed mode, multi-instance tests.
- OTel, Grafana, docs site, marketing site, framework examples, benchmarks, CI/release.

## Known blockers / environment limits

- System Go is `linux/386` with broken cgo headers; use `CGO_ENABLED=0` for builds/tests.
- No Node/npm toolchain observed for frontend work yet.
- No external provider credentials; live provider tests must remain opt-in.
- No external deployment/publish authorization.

## Next tasks (in order)

1. [done] Use SQLite-stored API keys for inference auth (hash lookup, revoked check), keep static config keys as fallback; add tests.
2. [done] Add project attribution to usage/trace records from authenticated key; enforce basic trace project scoping.
3. [done] Add usage export endpoint (`/v1/usage/export` CSV/JSON) and usage list filters (project_id, limit).
4. [done] Pricing registry wired into config (`pricing`), gateway cost estimation, and usage recording. Cost is decimal-safe minor units; unknown price recorded as `cost_known=false` with zero amount (never treated as known zero). Usage summary/export include cost-known fields.
5. [done] Budget config + in-memory reservation/settle basics added (`internal/budget`, server enforcement, config validation). Unknown-cost settles conservatively at reserved amount. Concurrency test included.
6. [done] Anthropic/Gemini/Ollama adapters added with mock contract tests; wired into gateway config types. Minimal mapping (chat + basic stream; embeddings unsupported for Anthropic/Gemini).
7. [done] Config plan/diff/apply/rollback CLI basics added (`internal/configmgr`, CLI subcommands). Atomic file replace + local history.
8. [done] Dashboard scaffold added (`apps/dashboard` source + embedded dist placeholder) and `/dashboard/` route served by gateway.
9. [blocked/partial] Postgres/Redis mode implementations not completed. Added env-gated integration test scaffold (`tests/integration_test.go`) that skips unless `TEST_POSTGRES_DSN` / `TEST_REDIS_ADDR` are set. No Postgres/Redis services available in this environment.
10. [partial] Basic CI workflow added (`.github/workflows/ci.yml`) and a small Go benchmark added. Docs/marketing site, release automation, SBOM/provenance, OTel/Grafana, and full benchmarks remain.
7. Add config plan/diff/apply/rollback CLI basics.
8. Scaffold embedded dashboard app and API endpoints.
9. Add Postgres/Redis modes and integration tests.
10. Add docs/marketing/CI/release/benchmarks.

## Resume note

- Last completed this turn: tasks 4-8 implemented and committed; task 9/10 partially scaffolded; security hardening started.
- Environment findings (2026-12-19): host is amd64 (`x86_64`), but installed Go is `go1.27.5 linux/386` at `/usr/local/go/bin/go` (cgo broken for 32-bit here). Node v24.18.0, npm 12.2.1, bun 1.4.4, docker 29.10.2, docker compose v5.8.1, psql, redis-cli are available on PATH. Use docker for amd64 race/integration verification when needed.
- Security progress: API key expiration added (migration 0005, store/CLI/server auth checks, tests). Base URL SSRF guard added in config validation (blocks metadata/private/link-local/non-local http; allows localhost for local provider types). Admin token config + `/v1/admin/*` bearer guard added (deny by default when admin token not configured). Admin project/key CRUD endpoints added (`/v1/admin/projects`, `/v1/admin/keys`, revoke) with audit log recording on create/revoke (migration 0006 audit_logs). Audit log list endpoint wired (`GET /v1/admin/audit-logs`). Dial-time outbound IP guard added for provider HTTP clients (blocks private/link-local/metadata; loopback allowed only for local endpoints; redirects disabled).
- This session (verified): config-level model allowlist/blocklist added (`access.allowed_models` / `access.blocked_models`, case-insensitive, blocklist wins) with server enforcement on chat+embeddings and tests. API key rotation workflow added (SQLite transactional rotate, admin `POST /v1/admin/keys/{id}/rotate`, CLI `keys rotate --id ...`, audit event, server/store tests). Admin session login/logout added (`POST /v1/admin/login`, `POST /v1/admin/logout`, in-memory session tokens accepted by admin auth middleware) with tests. Embedded dashboard replaced with a functional self-contained admin page (login, health, usage, projects, keys create/rotate/revoke, usage records, trace lookup, audit logs). Postgres storage adapter added (`internal/storage/postgres`, migrations 0001-0007, pgx driver) and wired into `start` + `keys` CLI. Shared storage contract test suite added (`internal/storage/contract_test.go`) and run against both SQLite and real Postgres (docker `postgres:16-alpine`, local container, `TEST_POSTGRES_DSN` env-gated) covering migrations/open, project/key create/lookup/list, key rotation+revocation, usage persistence+project filter, trace/audit persistence, budget reserve/settle/release idempotency, and concurrent reservation safety. SQLite `ReserveBudget` made idempotent for duplicate reservation IDs (matches Postgres). `CGO_ENABLED=0 go fmt/vet/test ./...` and Postgres-gated contract/integration tests passed.
- Credential management (verified): `internal/secrets` AES-256-GCM with AAD-bound encryption, versioned keyring (active+older keys), and tests. DB schema/migrations 0008 added for `provider_credentials` (SQLite+Postgres+project copy). Store CRUD/rotate/revoke/active-lookup methods added to both stores and covered by shared contract tests (real Postgres+SQLite). `internal/credentials.Manager` encrypts on create/rotate and decrypts for resolution; never exposes plaintext. Admin API endpoints added (`GET/POST /v1/admin/credentials`, rotate/revoke) with audit logging and server test proving secrets are not returned.
- Gateway credential resolution (verified): gateway now resolves upstream provider credentials per authenticated project via resolver (project ID from server auth context, never client-supplied). Decrypt/resolve happens per attempt; missing/revoked/undecryptable project credential fails the attempt (no silent cross-project fallback). Global config credentials remain policy-controlled (`security.allow_global_provider_credentials`, default true for backward compat). Gateway tests cover missing project credential denial when global disabled, project-scoped resolution, and resolution error no-fallback.
- This session (2026-12-19, continued): verified in-progress tenant-isolation changes; `/v1/usage/summary` now scoped by authenticated project (server passes auth project; SQLite/Postgres `UsageSummaryForProject` added). Added negative cross-tenant server tests (usage summary/export forced to auth project; trace get returns not-found for other project). Implemented basic provider/model authorization (item 2 partial): config `access.projects.<id>` policies (`allowed_models/blocked_models/allowed_providers/blocked_providers`), project-aware model check in server, provider+resolved-model enforcement in gateway before attempt. Config/gateway tests added.
- This session (autonomous continuation): hardened tenant isolation on read surfaces. Static/global config API keys (no project binding) are now rejected with 403 on `/v1/usage/summary`, `/v1/usage/export`, and `/v1/traces/{id}` when auth is enabled (prevents cross-tenant reads). `/v1/models` now filtered by project/model policy. Added server test `TestGlobalStaticKeyDeniedUsageAndTraceReads` and contract isolation assertions for per-project usage summary and cross-project credential non-visibility (SQLite + Postgres contract suite shape).
- This session (autonomous continuation, later): verified encrypted credential lifecycle with `internal/credentials` manager test (create/resolve/rotate/revoke, no plaintext, cross-project resolve denied). Fixed Postgres contract test DSN derivation to support non-`aigw_test` DB names. Added `internal/limiter` package (in-memory + Redis distributed RPM/concurrency limiter) with unit tests and env-gated Redis integration test (passed against docker redis:7-alpine). Redis limiter is not yet wired into server/config/runtime path; item 4 remains partial.
- Verification (actual): `CGO_ENABLED=0 /usr/local/go/bin/gofmt -l` on changed Go files (clean after fmt), `CGO_ENABLED=0 /usr/local/go/bin/go vet ./...` clean, `CGO_ENABLED=0 /usr/local/go/bin/go test ./...` pass.

## Still actionable next (exact)

1. **Wire Redis limiter into runtime (item 4)**: add config for distributed limiter (`storage.redis`/`limits`), construct `limiter.Redis` in `cmd/ai-gateway start` when distributed mode/redis configured, pass into server options, replace/augment `withRateLimit` to use limiter interface keyed by project/key/global and add concurrency acquire/release around chat+embeddings. Add server tests for limiter denial. Run Redis integration test (`TEST_REDIS_ADDR`).
2. **Multi-instance PostgreSQL budget verification (item 5)**: add env-gated integration test that runs two gateway/server instances against same Postgres and proves budget reservation/settle is atomic (no over-spend). Use real Postgres container.
3. **Provider/model authz hardening (items 1-2 remaining)**: add store-level negative isolation tests for budget/audit/project boundaries where missing; ensure admin cross-project behavior documented; confirm trace/usage responses never leak secrets.
4. **Production dashboard (items 6-7)**: rebuild `apps/dashboard` as real React+TS+Vite+Tailwind app with API integration (login, projects, keys, credentials, usage, traces, audit, health), add frontend unit tests and browser E2E tests.
5. **Observability (item 8)**: add OpenTelemetry traces/metrics export, Prometheus metrics hardening, Grafana dashboard/config.
6. **Security hardening (item 9)**: audit secret redaction in logs/errors/exports, tighten request validation, SSRF/DNS-rebind guards review, authz boundaries, headers/timeouts.
7. **CI (item 10)**: update `.github/workflows/ci.yml` to run Go tests, race (amd64), Postgres+Redis service integration tests, frontend tests.
8. **Docker/Northflank (items 11-12)**: production Dockerfile/build, compose, Northflank sandbox prep docs/config.
9. **Docs/marketing/examples (items 13-16)**: Astro+Tailwind marketing site, Astro Starlight docs, SEO/AEO/GEO/CTR, framework integration examples.
10. **Benchmarks/release/audit (items 17-20)**: reproducible benchmarks, GoReleaser + multi-platform/SBOM/provenance, final security/spec-compliance audit.

**Exact next implementation task:** wire `internal/limiter` into server/config/start command (Redis + in-memory fallback), add config schema/validation for redis address and concurrency limits, and add server tests proving distributed limiter denial path; then run Redis integration tests.
- Budget limitation: reserve is fixed per request (`reserve_per_request_minor_units`); unknown actual cost settles at reserved amount (conservative). Streaming settles conservatively. Server now prefers durable SQLite budget ledger callbacks when configured (reserve/settle/release, idempotent settle). Startup reconcile + stale-reservation expiry sweep and periodic 1m expiry worker added; TTL configurable via `budgets.reservation_ttl_sec` (default 600s). Still missing: richer reconciliation reporting, Postgres-backed accounting, and multi-instance consistency tests.
- Adapter limitation: Anthropic/Gemini are minimal chat/stream mappers; embeddings and advanced provider features are not implemented.
- Keep migrations in sync: `internal/storage/sqlite/migrations/` (embedded) and `migrations/sqlite/` (project copy).
- Use `CGO_ENABLED=0` with `/usr/local/go/bin/go` for build/test on this host; prefer dockerized amd64 Go for race tests.
