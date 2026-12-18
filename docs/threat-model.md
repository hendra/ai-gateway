# Threat Model

## Status

Phase 0 baseline. Must be revisited before each release milestone.

## Assets

- Upstream provider credentials (API keys/tokens).
- Virtual gateway API keys (auth material).
- Master encryption key / secret-manager credentials.
- Project configuration, routing policies, budgets.
- Usage/billing records and routing traces.
- Request/response metadata (and payloads if temporarily in memory).
- Admin sessions and audit logs.

## Trust boundaries

- External clients -> gateway inference API.
- Admin users -> admin/dashboard/config API.
- Gateway -> upstream provider APIs (internet).
- Gateway -> storage (SQLite local file / Postgres).
- Gateway -> Redis (distributed mode).
- Gateway -> custom provider endpoints (potentially untrusted network targets).
- CI/build pipeline -> release artifacts.

## Entry points

- `/v1/chat/completions`, `/v1/embeddings`, `/v1/models` (and future endpoints).
- Admin API/UI endpoints, config apply/export/rollback.
- Metrics/health/debug endpoints.
- Config file/env/CLI inputs.
- Upstream provider responses/SSE streams.

## Threats and mitigations

| Threat | Impact | Mitigation | Verification |
|---|---|---|---|
| Auth bypass (admin or inference) | Unauthorized access, data/cost abuse | Separate admin/inference auth; middleware-enforced; constant-time hash compare; no default admin password; localhost bind default | Unit/integration auth tests; negative endpoint tests |
| Authz bypass / cross-project leakage | Data exposure, key misuse, budget theft | Project-scoped authz at service/storage layer; scoped queries; cache keys include project boundary; per-project isolation tests | Integration tests for cross-project access (logs/config/keys/cache/budget) |
| Credential theft/leakage | Provider account compromise | Encrypt provider creds at rest; one-time virtual key display; store hashes only; redact logs/errors/exports/telemetry; no secrets in responses | Tests for redaction; code review; secret scanning |
| SQL injection | Data corruption/exposure | Parameterized queries (sqlc/pgx), no string-built SQL | Static review + tests with malicious inputs |
| SSRF / DNS rebinding / unsafe redirects | Internal network access, metadata theft | Validate URL scheme/host; restrict redirects; outbound policy; block/link-local/metadata by default for untrusted endpoints; resolve+pin/check IP policy; explicit trusted-local allowlist for Ollama | Unit tests for URL validation/resolution; integration tests with local mock targets |
| Resource exhaustion (large bodies, slow streams, concurrency) | DoS, cost spike | Body size limits, timeouts, concurrency limits, backpressure, rate limits, max stream duration | Load/fuzz tests; concurrency tests |
| XSS/CSRF in dashboard | Admin session compromise | Output encoding, CSP where feasible, CSRF protections for session-auth flows, SameSite cookies, strict CORS | Frontend tests; security review |
| Unsafe CORS/config | Unauthorized browser access | Deny-by-default CORS; explicit allowed origins; config schema validation | Config/unit tests |
| Malicious/invalid config | RCE-like behavior via endpoints, outage, policy bypass | Schema validation, dry-run/plan, atomic apply, versioned rollback, reject unknown dangerous fields | Config validation tests; apply/rollback tests |
| Sensitive telemetry/logging | PII/secret leakage | Prompt/response logging off by default; redaction; low-cardinality labels; no keys/prompts/request IDs as metric labels | Tests asserting no secret/payload in logs/metrics |
| Dependency/supply-chain risk | Compromise | Minimal deps, lockfiles, Dependabot/Renovate (later), govulncheck/npm audit, SBOM, provenance, signed/checksummed releases | CI security jobs |
| Budget/rate-limit race conditions | Overspend, unfair access | Atomic reserve/settle (DB tx/Redis Lua as appropriate), concurrency tests, idempotent settlement | Race detector + multi-instance integration tests |
| Ambiguous upstream execution | Double charge / wrong accounting | Retry classification; no unsafe replay on ambiguous timeout; unresolved reservation state; reconciliation | Failure-injection tests |
| Prompt/response storage risk | Privacy/compliance exposure | Default no payload storage; explicit opt-in retention policy; encryption/TTL when enabled | Config/tests |

## Data handling rules

- Provider credentials: encrypted at rest, never exported plaintext.
- Virtual keys: show full value once at creation; store hash only.
- Logs/traces: request IDs ok; no prompts/responses by default; redact sensitive headers/fields.
- Metrics: no high-cardinality or sensitive labels.
- Usage/cost: decimal-safe minor units; label estimated vs provider-reported vs simulated vs unknown.

## Residual risks (initial)

- Provider usage/cost reporting can be delayed/incomplete; hard budget enforcement has documented limits.
- Standalone mode has single-node limits (no distributed consistency).
- DNS rebinding protections depend on careful implementation; requires focused tests.
- Embedded dashboard attack surface requires ongoing CSP/CSRF/session hardening.

## Required security tests

- Auth/authz negative tests and cross-project isolation.
- Config validation and SSRF URL policy tests.
- Redaction tests (logs/exports/errors).
- Rate limit/budget concurrency race tests (`-race`, multi-instance).
- Fuzzing for JSON/SSE/config parsers.
- Dependency and container scans in CI before release.
