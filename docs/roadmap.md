# Roadmap

## Release principles

- Ship a working, maintainable MVP before broad feature breadth.
- Each phase has acceptance criteria and verified tests.
- No feature is "done" without docs, security checks, and disclosed limits.

## Phase 0 - Research and planning (now)

Deliver:
- AGENTS.md
- Architecture, competitive analysis, threat model, implementation plan, release checklist
- ADRs

Exit criteria:
- Scope, risks, and milestones documented.
- MVP vs deferred features explicit.

## Phase 1 - Functional standalone gateway (v0.1.0 target)

- Go executable + config loading/validation
- HTTP server + health endpoints
- Deterministic mock provider
- OpenAI adapter + OpenAI-compatible adapter
- `POST /v1/chat/completions` (non-stream + SSE stream)
- Request cancellation/client disconnect handling
- Basic model aliases
- SQLite initialization/migrations
- Docker dev workflow, Makefile basics
- Unit + contract tests

Exit criteria:
- Starts locally; mock completion works with no paid credentials.
- Streaming works reliably; compatible SDK can connect via base URL.
- Relevant tests pass (reported with actual commands).

## Phase 2 - Routing and reliability (v0.2.0)

- Anthropic, Gemini, Ollama adapters
- Priority/weighted routing, fallback
- Circuit breakers, bounded retries, backoff+jitter
- Capability-aware routing
- Explainable routing traces
- Failure simulation scenarios

## Phase 3 - Security and usage management (v0.3.0)

- Admin auth (no default password), projects, virtual API keys
- Secure provider credential storage
- Project isolation
- Local rate limiting
- Usage accounting + pricing registry
- Budget reserve/settle/reconcile
- Audit logs

## Phase 4 - Embedded dashboard (v0.4.0)

- React/Vite/TS dashboard embedded via `go:embed`
- Setup, providers, routes, projects, keys, request inspector, usage/costs, simulator
- Runs without Node in production

## Phase 5 - Config as code (v0.5.0)

- config validate/plan/apply/export/rollback
- Config versioning + diff + atomic activation
- GitOps docs and CLI improvements

## Phase 6 - Distributed production (v0.6.0)

- Postgres storage + Redis rate limiting/budgets coordination
- Multi-instance behavior (tested)
- OTel/Prometheus/Grafana examples
- Production docker compose

## Phase 7 - Release readiness (v1.0.0 gate)

- Docs site (Astro Starlight)
- Framework integration examples + smoke tests
- Reproducible benchmarks
- Security regression testing
- Release automation, multi-platform binaries/images, SBOM/provenance
- K8s/Helm docs

## Phase 8 - Advanced (post-v1, demand-driven)

- Semantic caching (with quality/privacy/isolation evaluation)
- Advanced evaluation/quality-aware routing/shadow traffic
- Prompt management, more multimodal APIs/providers
- MCP gateway capabilities, guardrails, plugin architecture

Only implement when real user demand and maintenance capacity justify it.
