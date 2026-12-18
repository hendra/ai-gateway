# AI Gateway

**One gateway. Any model. Full control.**

A lightweight, self-hostable AI gateway built with Go, designed for developers, startups, and production SaaS applications.

AI Gateway is an open-source, self-hostable AI gateway (in development). It provides one OpenAI-compatible API in front of multiple LLM providers with routing, reliability controls, usage tracking, budgets, and an embedded dashboard.

## Status

Phase 0 (planning docs) and Phase 1 foundation slice are in progress.

What works in this repository now (source-level, first milestone slice):
- Go gateway executable scaffold (`init`, `start`, `version`)
- YAML config loading with env var expansion and validation
- Deterministic mock provider (no paid API keys required)
- OpenAI-compatible upstream adapter (chat completions JSON + SSE) for `openai` and `compatible` provider types
- OpenAI-compatible `POST /v1/chat/completions` (JSON and SSE streaming)
- Basic model alias / route resolution
- `GET /healthz`, `GET /readyz`, `GET /v1/models`
- SQLite initialization and basic migrations on startup (standalone mode)
- Request ID, JSON error responses, graceful shutdown
- Docker dev workflow (`Dockerfile`, `compose.yaml`)

Not yet implemented:
- Anthropic/Gemini/Ollama native adapters
- Admin auth, projects, virtual keys, budgets, rate limits
- Embedded dashboard
- Postgres/Redis distributed mode
- Benchmarks and release artifacts

## Quick start (local, mock provider)

Prerequisites: Go 1.24+.

```bash
# from repository root
go run ./cmd/ai-gateway init --config ai-gateway.yaml
go run ./cmd/ai-gateway start --config ai-gateway.yaml
```

### Docker (dev)

```bash
docker compose up --build
```

In another terminal:

```bash
curl http://127.0.0.1:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "messages": [
      {"role": "user", "content": "Hello!"}
    ]
  }'
```

Streaming:

```bash
curl http://127.0.0.1:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "stream": true,
    "messages": [
      {"role": "user", "content": "Hello!"}
    ]
  }'
```

## Configuration

See `configs/config.example.yaml`. Config supports `${ENV_VAR}` expansion.

Minimal example:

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

## Development

```bash
make fmt
make test
make test-race
make build
```

## Documentation

- [Architecture](docs/architecture.md)
- [Competitive analysis](docs/competitive-analysis.md)
- [Threat model](docs/threat-model.md)
- [Roadmap](docs/roadmap.md)
- [Implementation plan](docs/implementation-plan.md)
- [Release checklist](docs/release-checklist.md)
- [ADRs](docs/adr/)

## Security

- Standalone mode binds to `127.0.0.1` by default.
- No default admin password is shipped.
- Do not expose the gateway publicly without authentication and network controls (auth features are in progress).
- See [Threat model](docs/threat-model.md).

## License

Apache License 2.0. See [LICENSE](LICENSE).
