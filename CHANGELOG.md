# Changelog

All notable changes to this project will be documented in this file.

The format is based on Keep a Changelog, and this project follows Semantic Versioning.

## [Unreleased]

- No unreleased changes recorded yet.

## [0.1.0-rc.1] - 2026-12-19

### Added
- OpenAI-compatible chat completions, embeddings, and models endpoints.
- Provider adapters: mock (deterministic), OpenAI, OpenAI-compatible upstreams, Anthropic, Gemini, Ollama.
- Routing with fallbacks, bounded retries, circuit breaker, and explainable traces.
- SQLite persistence for usage, traces, projects, API keys, audit logs, credentials metadata, and budget reservations.
- AES-256-GCM credential encryption with project-scoped resolution and rotation/revocation.
- Budget reservation/settle/release flow with DB-backed path and Postgres multi-instance verification.
- Redis-backed rate/concurrency limiter path and multi-instance Redis integration test.
- Admin/dashboard API and embedded React + Vite + Tailwind dashboard.
- Prometheus metrics endpoint and OTEL trace configuration hooks.
- Docs (Astro Starlight), marketing site (Astro + Tailwind), examples, smoke scripts, Docker/Northflank artifacts.
- Release/community docs: SECURITY, CONTRIBUTING, CODE_OF_CONDUCT, issue/PR templates.

### Fixed
- Postgres budget reservation now allows unconfigured project scopes (no limit row means unlimited/no enforcement), matching SQLite behavior.
- DB budget reservation IDs now use request-scoped IDs to avoid collision risk.
- Dashboard lint/typecheck command added (`tsc --noEmit`); tsconfig excludes test files.
- Replaced obsolete Redis integration placeholder with real Docker Redis multi-instance limiter integration test.

### Security
- Admin token/session auth for admin endpoints.
- Project-scoped API keys (hashed storage) and authz checks for usage/trace reads.
- Global API key denied for project-scoped usage/trace endpoints.
- SSRF/outbound protections for provider base URLs (scheme/host validation, redirect blocking, private/link-local IP blocking with explicit localhost exception for trusted local providers).
- Request body size limits and security response headers.
- Dependency vulnerabilities remediated; `govulncheck` clean.

### Verification (local)

- `go fmt`/`go vet` clean.
- `go test ./...` pass.
- `go test -race ./...` pass with real Docker Postgres/Redis env.
- Postgres contract/concurrency and multi-instance budget tests pass.
- Redis limiter and multi-instance Redis integration tests pass.
- Dashboard lint/typecheck/unit/build and browser E2E smoke pass.
- Docs/marketing builds pass.
- Docker build and runtime smoke pass.
- GoReleaser check/snapshot pass; checksums and SBOMs generated.

### Known limitations / external blockers

- No live external provider credential contract tests.
- No GitHub Actions runner execution, tag, publish, or provenance publication from this environment.
- No Northflank provisioning/runtime validation (no platform access).
- No external DAST/third-party pentest.
- Streaming usage/cost accounting is conservative and does not persist token usage rows.
