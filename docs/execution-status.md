# Execution Status

Last updated: 2026-12-19 (final local RC audit/verification)
Branch: `main`

## Current verification evidence

Environment: `go1.27.5 linux/amd64`, `CGO_ENABLED=1` available. Docker 29.10.2 / Compose v5.8.1. Node v24.18.0, bun 1.4.4, google-chrome available.

Executed locally:

- `gofmt -l $(git ls-files '*.go')` -> clean.
- `CGO_ENABLED=1 /usr/local/go/bin/go vet ./...` -> pass.
- `CGO_ENABLED=1 /usr/local/go/bin/go test ./... -count=1` -> pass.
- `TEST_POSTGRES_DSN=postgres://postgres:postgres@127.0.0.1:55433/aigw_test?sslmode=disable TEST_REDIS_ADDR=127.0.0.1:56380 CGO_ENABLED=1 /usr/local/go/bin/go test -race ./... -count=1` -> pass (all packages).
- Confirmed env-gated runs: `TestPostgresContract`, `TestPostgresConcurrentReservations`, `TestPostgresMultiInstanceBudgetAtomicity`, `TestRedisLimiterIntegration` passed. `TestRedisIntegration` replaced with real Docker Redis multi-instance integration test; passes.
- `CGO_ENABLED=0 go build ./cmd/ai-gateway` -> pass.
- Cross-platform builds: linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 -> pass.
- `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` -> no vulnerabilities found (after dependency upgrades).
- Dashboard: `make dashboard-lint` pass, `bun test src/utils.test.ts` pass (4/4), `bun run build` pass, `scripts/dashboard-e2e.sh` pass, `scripts/dashboard-e2e-interactive.sh` pass.
- Docs/marketing: `bun run build` in `apps/docs` pass (8 pages), `bun run build` in `apps/marketing` pass.
- Smoke: `bash scripts/examples-smoke.sh` pass.
- Docker: `docker build -t ai-gateway:rc-test .` pass; runtime smoke (`/healthz`, `/v1/models`, `/v1/chat/completions` with `model=default`) pass using image default config.
- GoReleaser: `/tmp/opencode/goreleaser check` pass; `/tmp/opencode/goreleaser release --snapshot --clean --skip=publish` pass (6 platform archives, checksums, 6 SBOMs).

## Fixes applied in this audit

- Fixed Postgres budget reservation to allow unconfigured project scopes (no limit row => unlimited/no enforcement, consistent with SQLite). Regression added to `internal/storage/contract_test.go`.
- Made DB budget reservation IDs request-scoped to avoid nanosecond collision risk (`internal/server/server.go`).
- Fixed dashboard TypeScript check scope by excluding `src/**/*.test.ts` in `apps/dashboard/tsconfig.json`.
- Upgraded vulnerable Go dependencies (otel/x/net/x/text/pgx etc.); `govulncheck` clean.

## Blockers (external / not locally actionable)

- GitHub Actions CI/release execution on GitHub runners (workflows present; local equivalents passed).
- Tag/publish/release provenance on GitHub.
- Northflank provisioning/runtime validation (no credentials/platform access).
- Live provider credentials/contract tests.
- External DAST/third-party pentest.

## Readiness

- Open-source release candidate: READY (local).
- Public mock-provider demonstration: READY.
- Managed SaaS beta: CONDITIONALLY READY, blocked on hosted ops/platform validation.
- Paying-customer production deployment: NOT READY.

See `docs/final-audit.md` and `docs/release-readiness.md`.
