# Security and Spec Compliance Audit (2026-12-19, updated)

Scope: local code/config review and executed tests in this environment. This is not a third-party penetration test or a production certification.

## Evidence (executed this session)

- `CGO_ENABLED=1 /usr/local/go/bin/go test -race ./... -count=1` passed on linux/amd64 (go1.27.5).
- `CGO_ENABLED=1 go test -race ./internal/limiter ./tests ./internal/storage ./internal/storage/sqlite ./internal/storage/postgres -run 'TestRedisLimiter|TestBudgetReserveSettleAcrossTwoInstances|TestPostgres|TestRedis|TestContract' -count=1` passed with Docker Postgres/Redis env vars set.
- `CGO_ENABLED=0 /usr/local/go/bin/gofmt -l ...` clean.
- GitHub workflow YAML parse check passed (`python3` yaml.safe_load for `.github/workflows/*.yml`).
- GoReleaser v2.20.6 snapshot build passed locally: `goreleaser release --snapshot --clean --skip=publish` with syft on PATH (linux/darwin/windows amd64+arm64 archives, checksums, SBOMs generated).
- Docker production image build passed (`docker build -t ai-gateway:local-test .`).
- Docker runtime smoke passed: container started with default config, `GET /v1/models` returned configured route, `POST /v1/chat/completions` with model `default` returned a mock completion.
- Dashboard unit tests passed (`bun test src/utils.test.ts`, 4 pass).
- Dashboard build passed (`bun run build` in `apps/dashboard`).
- Dashboard smoke E2E passed (`bash scripts/dashboard-e2e.sh`).
- Dashboard interactive E2E passed (`bash scripts/dashboard-e2e-interactive.sh`).

## Previous evidence (same day, recorded)

- `CGO_ENABLED=0 go vet ./...` passed.
- `CGO_ENABLED=0 go test ./...` passed.
- Env-gated distributed Postgres/Redis tests passed (non-race run).
- `bash scripts/examples-smoke.sh` passed.
- Docs/marketing builds passed (`bun run build`).
- Benchmark smoke recorded (`docs/benchmarks/2026-12-19-local-mock-benchmark.md`).

## Security checks

### Authn/authz
- API auth supports static keys and DB-backed project keys (hashed). Admin endpoints require admin token or valid admin session.
- Usage/trace reads are scoped; global static keys denied for project-scoped reads when auth is enabled.
- Project/model/provider policy checks exist in config and request path.

### Secrets
- Provider credentials are encrypted at rest (AES-256-GCM) with versioned master key; no plaintext return from admin API.
- Credential API responses contain metadata only.
- Logging middleware logs method/path/status/duration/request_id only; request bodies/prompts/Authorization values are not logged.
- Config supports env substitution; real secrets must not be committed.

### SSRF / outbound
- Provider base URL validation blocks non-http(s), internal metadata hostnames, and private/link-local IP literals (with localhost allowance for explicit local providers).
- Provider HTTP clients use netguard transport that resolves DNS and blocks private/loopback/link-local/multicast/unspecified targets unless loopback is explicitly allowed for localhost base URL.
- Redirects are disabled (`ErrUseLastResponse`).

### Request limits / abuse controls
- Chat/embeddings handlers use `MaxBytesReader` (2 MiB).
- Admin JSON handlers use `LimitReader`.
- Rate/concurrency limiter exists (in-memory and Redis-backed modes).
- Budget reserve/settle prevents known overrun; unknown cost settles conservatively at reserve.

### Observability
- `/metrics` requires admin token/session when admin token is configured; localhost standalone without admin token remains open (documented tradeoff).
- OTEL spans avoid prompt/message/authorization attributes (tests assert absence).

### Dashboard
- Dashboard is an admin UI served by gateway; session token stored in browser sessionStorage (not localStorage).
- Secret display is limited to create/rotate responses; UI shows one-time secret banner and does not persist it.
- UI uses server-side project filter for usage export and local display filtering; no secret values rendered from stored credential records.

## Findings / limitations

- No external DAST, SAST dependency scan, or third-party pentest executed in this environment.
- DNS rebinding is mitigated by resolve-then-dial checks in netguard and redirect blocking; no custom DNS rebinding integration harness was executed.
- GoReleaser snapshot was verified locally; actual tagged release workflow execution on GitHub was not performed.
- GitHub Actions CI was not executed on GitHub runners from this environment (workflow YAML validated locally; local equivalent commands passed).
- Northflank deployment was not provisioned/validated on the platform (no credentials/resources). Deployment notes and container image/runtime smoke are prepared.
- No live external provider credentials; live provider contract/integration tests not executed.
- Dashboard is functional but minimal (no full role editor, no config mutation UI). This is a product/UI limitation, not a confirmed security defect.

## Spec compliance summary (high level)

- OpenAI-compatible chat/embeddings/models: implemented and smoke-tested (mock).
- Routing/fallback/retry/circuit breaker + explainable traces: implemented.
- Auth, project keys, budgets, usage, audit logs, encrypted credentials: implemented.
- Standalone SQLite mode: implemented/verified locally.
- Distributed Postgres/Redis support: implemented; env-gated integration tests passed (including race run this session).
- Dashboard: functional React/Vite/Tailwind admin UI with smoke/e2e scripts passing.
- Observability: Prometheus metrics + OTEL trace wiring present.
- Release/packaging: Dockerfile/compose/Goreleaser config/workflows present; local snapshot+SBOM build verified.
