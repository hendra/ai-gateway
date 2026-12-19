# Changelog

All notable changes to this project should be documented in this file.

## Unreleased

### Added
- OpenAI-compatible gateway API (chat completions, embeddings, models) with SSE streaming.
- Provider adapters: mock, OpenAI/OpenAI-compatible, Anthropic, Gemini, Ollama.
- Routing with fallback, bounded retries, circuit breaker, and explainable traces.
- Admin auth, project API keys, project/provider/model policy checks, encrypted provider credentials, and audit logs.
- Usage recording, pricing-based cost estimation, and budget reserve/settle lifecycle.
- Rate/concurrency limiting (in-memory and Redis-backed).
- SQLite and PostgreSQL storage paths; Redis coordination for distributed limits.
- Embedded React/TypeScript admin dashboard.
- Prometheus metrics, OpenTelemetry tracing hooks, and Grafana/Prometheus starter artifacts.
- Docker/compose setup, examples, benchmark script, docs site, marketing site, and GoReleaser release workflow.

### Security
- Localhost bind by default in standalone mode.
- No default admin password.
- Secret redaction in admin APIs/exports; encrypted credential storage.
- Outbound target guard for custom provider endpoints.

### Verification notes
- Local Go tests, race tests, dashboard tests/build, docs/marketing builds, Docker build/smoke, and GoReleaser snapshot were executed in development environments (see `docs/execution-status.md`).
- External GitHub runner execution, Northflank provisioning, live provider credentials, and third-party DAST/pentest remain environment-dependent.
