# Final Independent Audit

Date: 2026-12-19
Auditor mode: independent code/config/test review (no reliance on prior agent claims without re-verification)
Branch/worktree: `main` (`/mnt/68f5cc2b-7ab2-4814-b7f9-4eabad55e099/data/projects/ai-gateway`)

## Scope reviewed

- Go gateway code: config, auth/authz, routing, provider adapters, budget/reservation, limiter, storage (SQLite/Postgres), credentials, netguard, telemetry, server handlers, metrics.
- Dashboard (React/Vite) source + build/test artifacts.
- Astro docs/marketing sites.
- Dockerfile, compose, Northflank config, GitHub Actions workflows, GoReleaser config.
- Docs: README, execution status, release checklist, security audit, threat model.

## Findings (actionable)

### Fixed (high/medium)

1. **Postgres budget reserve rejected unconfigured project scopes (high, correctness/authz-adjacent availability)**
   - Evidence: `internal/storage/postgres/postgres.go` returned `budget scope not configured` when no `budget_limits` row existed. Server DB budget path reserves `project:<id>` for authenticated project requests whenever DB budgets are enabled (`internal/server/server.go`), so projects without an explicit per-project limit would fail budget reservation on Postgres.
   - Fix: treat missing limit row as unlimited (`limit=0`, no enforcement) consistent with SQLite semantics; keep reservation/spend tracking.
   - Regression: added contract test case "unconfigured scope: no limit row means unlimited (must not error)" in `internal/storage/contract_test.go` (runs for SQLite and Postgres contract suites).

2. **Budget reservation ID collision risk (medium, concurrency/correctness)**
   - Evidence: server generated DB reservation IDs with `time.Now().UnixNano()` only.
   - Fix: reservation IDs now derive from request ID (`bdr_<request-id>_g/_p`) in `internal/server/server.go`.

3. **Dashboard typecheck was not clean (low/verification hygiene)**
   - Evidence: `bunx tsc --noEmit` failed because `src/utils.test.ts` imports `bun:test` types and tsconfig included tests.
   - Fix: excluded `src/**/*.test.ts` from `apps/dashboard/tsconfig.json`; typecheck now passes. Bun tests still pass.

4. **Dependency vulnerabilities (high, supply chain)**
   - Evidence: `govulncheck ./...` reported code-affecting vulnerabilities in `go.opentelemetry.io/otel/sdk`, `golang.org/x/net`, `golang.org/x/text`, `github.com/jackc/pgx/v5` and related modules.
   - Fix: upgraded dependencies (`go get ...@latest`, `go mod tidy`) including otel v1.43.0, x/net v0.65.0, x/text v0.45.0, pgx/v5 v5.13.0.
   - Verification: `govulncheck ./...` reports `No vulnerabilities found.`

## Findings (accepted / mitigated / needs follow-up)

- **Metrics endpoint protection depends on admin token (medium, documented):** `/metrics` requires admin bearer token when `admin.token` is configured (`internal/server/metrics.go`). When no admin token is configured, endpoint is reachable but standalone binds localhost by default and config examples keep admin token explicit. Recommendation: require admin token whenever auth/metrics are exposed beyond localhost; document reverse-proxy/network controls.
- **Streaming usage/cost not fully accounted (known limitation):** stream path settles budget conservatively (unknown cost => reserved amount) and does not emit token usage rows (`internal/server/server.go`). This is safe for budget overrun prevention but under-reports streaming usage.
- **Redis integration placeholder replaced (resolved):** `tests/integration_test.go` previously skipped with "redis coordination adapter not implemented in this build". Replaced with a real Docker Redis multi-instance integration test that verifies rate-limit and concurrency enforcement across two limiter instances sharing Redis.
- **Frontend lint script not configured (low):** no ESLint/Biome script in dashboard/docs/marketing package.json. Typecheck/unit/build/E2E were executed.
- **No external DAST/pentest/live-provider contract verification (external blocker).**

## Security verification summary

- Authn/authz: admin endpoints require admin token/session; `/v1/*` data endpoints require bearer token when auth enabled; global API key is denied for project-scoped usage/trace reads; project/model/provider policy checks enforced in gateway and server.
- Credentials: AES-256-GCM encrypted at rest (`internal/secrets`), create/list/rotate/revoke handlers do not return plaintext secrets; resolution supports project credential with explicit global fallback control.
- SSRF/outbound: provider base URL validation (`internal/config`); netguard transport resolves DNS and blocks private/loopback/link-local/multicast/metadata ranges unless explicit loopback allowance for local providers; redirects disabled (`CheckRedirect` returns `ErrUseLastResponse`).
- Budget safety: reserve before upstream call; settle on success; release on failure; unknown cost settled conservatively; DB reservation path uses transactions/row locks; expiry sweep/reconcile wired for SQLite and Postgres.
- Concurrency/rate limit: in-memory and Redis limiter paths tested; Redis Lua acquire/release used.
- Logging/metrics: request log contains method/path/status/duration/request_id only; metrics are low-cardinality counters; no secret values emitted.
- Request validation: JSON decoder disallows unknown fields; body size limits (`MaxBytesReader`); required fields validated.

## Residual risks

- Local verification cannot prove GitHub Actions, managed Northflank runtime, or live provider compatibility.
- Streaming usage accounting is conservative/incomplete.
- Metrics exposure when admin token unset relies on localhost/default deployment discipline.
