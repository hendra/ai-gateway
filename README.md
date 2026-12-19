# AI Gateway

**One gateway. Any model. Full control.**

AI Gateway is an open-source, self-hostable AI gateway. It provides one OpenAI-compatible API in front of multiple LLM providers with routing, reliability controls, usage tracking, budgets, and an embedded dashboard.

## What is implemented

- OpenAI-compatible API: `POST /v1/chat/completions` (JSON + SSE), `POST /v1/embeddings`, `GET /v1/models`
- Provider adapters: mock (deterministic, no credentials), OpenAI, OpenAI-compatible upstreams, Anthropic, Gemini, Ollama
- Routing: priority/weighted strategies, fallback, bounded retries with backoff+jitter, circuit breaker, explainable request traces
- Security and control: admin token auth, project API keys (hashed), project/provider/model policy checks, encrypted provider credentials (AES-256-GCM), audit logs
- Limits and cost controls: rate/concurrency limiting (in-memory or Redis), budget reserve/settle lifecycle, usage records and cost estimation
- Storage modes: standalone (SQLite) and distributed (PostgreSQL + Redis)
- Observability: Prometheus metrics (`/metrics`, admin-protected when admin token is configured), OpenTelemetry tracing hooks, structured logs
- Dashboard: embedded React/TypeScript/Vite/Tailwind admin UI (served by the Go binary)
- Tooling/docs: Dockerfile, compose, Makefile, Astro Starlight docs, Astro marketing site, examples, benchmark script, GoReleaser config

## Quick start (local, mock provider)

Prerequisites: Go 1.24+.

```bash
# from repository root
cp configs/config.example.yaml ai-gateway.yaml
go run ./cmd/ai-gateway start --config ai-gateway.yaml
```

In another terminal:

```bash
curl http://127.0.0.1:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

Streaming:

```bash
curl http://127.0.0.1:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "stream": true,
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

## Docker

```bash
docker compose up --build
```

The container image includes `configs/config.container.yaml` (binds `0.0.0.0:8080`, SQLite at `/app/data/ai-gateway.db`). Override config/secrets for real deployments.

## Configuration

See `configs/config.example.yaml`. Config supports `${ENV_VAR}` expansion.

Minimal standalone example:

```yaml
server:
  host: 127.0.0.1
  port: 8080
  mode: standalone

providers:
  mock:
    type: mock
    model: mock-model

routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model
```

For distributed mode, configure PostgreSQL storage and Redis (`storage.driver: postgres`, DSN, Redis address). See `docs/deployment.md` and `deploy/northflank/README.md`.

## Security defaults

- Standalone mode binds to `127.0.0.1` by default.
- No default admin password is shipped; set `admin.token` before exposing admin endpoints.
- Provider credentials are encrypted at rest when an encryption key is configured; secrets are not returned by admin APIs.
- Custom provider endpoints are guarded by outbound network checks (private/loopback/link-local targets blocked unless explicitly allowed for trusted local providers).
- Do not expose the gateway publicly without authentication and network controls.

## Development and verification

```bash
make fmt
make test
make build
```

Additional checks:

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./... -count=1
CGO_ENABLED=1 go test -race ./internal/... ./tests -count=1
bash scripts/examples-smoke.sh
```

Dashboard:

```bash
cd apps/dashboard
bun install
bun test src/utils.test.ts
bun run build
```

## Supported providers (v0.1.0-rc.1)

| Provider | Type | Chat | Stream | Embeddings | Verification level |
|---|---|---:|---:|---:|---|
| Mock | `mock` | yes | yes | yes | locally verified (deterministic, used in CI/local smoke/E2E) |
| OpenAI | `openai` | yes | yes | yes | implemented + unit/contract tests; no live credential test in this environment |
| OpenAI-compatible | `compatible` | yes | yes | yes | implemented + unit/contract tests; no live upstream credential test in this environment |
| Anthropic | `anthropic` | yes | yes | no (not supported by adapter) | implemented + unit/contract tests; no live credential test in this environment |
| Gemini | `gemini` | yes | yes | no (not supported by adapter) | implemented + unit/contract tests; no live credential test in this environment |
| Ollama | `ollama` | yes | yes | yes (OpenAI-compatible endpoint) | implemented + unit/contract tests; no live Ollama runtime test in this environment |

Capability notes: unsupported operations return explicit errors; no silent parameter dropping is intended. Real provider behavior must be validated with credentials before production use.

## Verification status

- **Implemented:** features present in code and covered by local tests/smoke where applicable.
- **Locally verified:** passed in this environment (Go fmt/vet/tests/race/integration with Docker Postgres+Redis, govulncheck, dashboard lint/typecheck/unit/build/E2E, docs/marketing builds, Docker build+smoke, GoReleaser check+snapshot, checksum/SBOM verification).
- **Externally verified:** requires GitHub Actions runners, published artifacts, Northflank/platform runtime, or live provider credentials (not completed here).

## Documentation

- [Docs site source](apps/docs)
- [Architecture](docs/architecture.md)
- [Deployment](docs/deployment.md)
- [Roadmap](docs/roadmap.md)
- [Implementation plan](docs/implementation-plan.md)
- [Threat model](docs/threat-model.md)
- [Security audit](docs/security-audit-2026-12-19.md)
- [Observability](docs/observability.md)
- [Release checklist](docs/release-checklist.md)
- [Release readiness](docs/release-readiness.md)
- [Execution status](docs/execution-status.md)
- [Security policy](SECURITY.md)
- [Contributing](CONTRIBUTING.md)

## Known limitations

- Real GitHub Actions CI/release runs, Northflank provisioning, and live third-party provider contract tests require external credentials/platform access and were not executed in this environment.
- Distributed Postgres/Redis integration tests are env-gated (`TEST_POSTGRES_DSN`, `TEST_REDIS_ADDR`); run them with real services before production rollout.
- The dashboard is operationally usable but intentionally minimal (no full config mutation/role editor UI).
- Performance numbers are environment-specific; use `scripts/benchmark.sh` and the recorded artifact in `docs/benchmarks/` as a starting point, not a universal claim.

## License

Apache License 2.0. See [LICENSE](LICENSE).
