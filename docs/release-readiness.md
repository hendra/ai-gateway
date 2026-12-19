# Release Readiness

Date: 2026-12-19
Scope: local release-candidate verification on `main` (no publish/deploy)

## Evidence (executed locally)

### Go

- Format: `gofmt -l $(git ls-files '*.go')` -> no output (clean).
- Vet: `CGO_ENABLED=1 /usr/local/go/bin/go vet ./...` -> pass.
- Tests: `CGO_ENABLED=1 /usr/local/go/bin/go test ./... -count=1` -> pass.
- Race: `TEST_POSTGRES_DSN=postgres://postgres:postgres@127.0.0.1:55433/aigw_test?sslmode=disable TEST_REDIS_ADDR=127.0.0.1:56380 CGO_ENABLED=1 /usr/local/go/bin/go test -race ./... -count=1` -> pass.
- Integration (env-gated, confirmed run): `go test -race ./internal/storage ./tests ./internal/limiter -run 'TestPostgres|TestRedis|TestBudgetReserveSettleAcrossTwoInstances' -v` -> Postgres contract passed, Postgres concurrent reservations passed, Postgres multi-instance budget atomicity passed, Redis limiter integration passed. Replaced obsolete `TestRedisIntegration` placeholder with real Docker Redis multi-instance integration test (`tests/integration_test.go`) verifying cross-instance rate-limit and concurrency enforcement; it passes.
- Build: `CGO_ENABLED=0 go build -o /tmp/opencode/aigw-build-check ./cmd/ai-gateway` -> pass.
- Cross-platform builds: `GOOS/GOARCH=linux/amd64,linux/arm64,darwin/amd64,darwin/arm64,windows/amd64 CGO_ENABLED=0 go build ./cmd/ai-gateway` -> pass.

### Frontend / sites

- Dashboard lint/typecheck: `make dashboard-lint` (`tsc --noEmit`) -> pass (tsconfig excludes `*.test.ts`).
- Dashboard unit tests: `cd apps/dashboard && bun test src/utils.test.ts` -> 4 pass, 0 fail.
- Dashboard production build: `cd apps/dashboard && bun run build` -> pass.
- Dashboard E2E smoke: `bash scripts/dashboard-e2e.sh` -> `dashboard-e2e: ok`.
- Dashboard E2E interactive (Playwright/Chromium): `bash scripts/dashboard-e2e-interactive.sh` -> passed (login/create project/create key/usage/trace/audit checks).
- Docs build: `cd apps/docs && bun run build` -> 8 pages built.
- Marketing build: `cd apps/marketing && bun run build` -> 1 page built.

### Packaging / runtime

- Docker build: `docker build -t ai-gateway:rc-test .` -> pass.
- Docker runtime smoke: container started with default image config (`/app/config.yaml`), `GET /healthz` ok, `GET /v1/models` ok, `POST /v1/chat/completions` (model `default`) returned mock completion.
- GoReleaser config: `/tmp/opencode/goreleaser check` -> 1 configuration file validated.
- GoReleaser snapshot: `PATH=/tmp/opencode:$PATH /tmp/opencode/goreleaser release --snapshot --clean --skip=publish` -> succeeded; linux/darwin/windows amd64+arm64 archives built, source archive built, checksums (`dist/checksums.txt`) generated, 6 SBOMs generated.

### Security / deps

- `govulncheck ./...` -> `No vulnerabilities found.` (after dependency upgrades).
- Manual audit fixes applied: Postgres budget reservation for unconfigured project scope, request-scoped DB reservation IDs, dashboard tsconfig typecheck scope. See `docs/final-audit.md`.

## Not executed locally / external blockers

- GitHub Actions CI/release workflows not executed on GitHub runners (workflow files exist; local equivalent commands passed).
- No tag pushed / no GoReleaser publish / no GitHub release / no image publish.
- Northflank not provisioned or validated (no platform credentials/resources).
- No live external provider credentials; no live provider contract tests.
- No external DAST/third-party pentest.

## Readiness verdicts

- **Open-source release candidate:** READY (locally verified). Remaining before public release: run GitHub CI on clean runner, tag release, verify release artifacts/images/provenance on GitHub.
- **Public mock-provider demonstration:** READY. Docker image builds and serves mock route; dashboard/docs/marketing build.
- **Managed SaaS beta:** CONDITIONALLY READY (technical), BLOCKED for actual beta launch. Needs hosted Postgres/Redis environment validation on target platform, secrets/provisioning, auth/tenant operational controls review, backups/monitoring/runbook, and CI/release execution.
- **Paying-customer production deployment:** NOT READY. Needs platform deployment validation (Northflank/target), real provider credentials and contract tests, production observability/alerting, backup/restore drills, SLO/incident runbooks, external security review/DAST, and verified release pipeline.

## Exact release instructions (external)

1. Push branch and open/merge PR after GitHub CI passes (`.github/workflows/ci.yml`).
2. Confirm CI green on `main` (Go tests/race, dashboard checks, docs/marketing builds).
3. Create and push a semver tag (for example `v0.1.0-rc.1`): `git tag v0.1.0-rc.1 && git push origin v0.1.0-rc.1`.
4. Verify `.github/workflows/release.yml` GoReleaser job publishes archives/checksums/SBOM/provenance as configured.
5. Verify GHCR image workflow publishes `ghcr.io/<owner>/ai-gateway:<tag>` and `:latest` for tag builds.
6. For Northflank sandbox: provision service from `deploy/northflank/ai-gateway.json`/README, set secrets (`AI_GATEWAY_MASTER_KEY`, admin token, provider keys as needed), use container config, confirm `/healthz` and authenticated admin/API flows.
7. Run live provider smoke tests with real credentials (chat + stream + embeddings where supported) and record results.
