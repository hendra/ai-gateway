# Architecture

## Status

Proposed baseline (Phase 0). This document defines the initial architecture for `ai-gateway` and will be updated as implementation lands.

## Goals

- Single-binary, self-hostable AI gateway with OpenAI-compatible API.
- Unified access to multiple LLM providers with explainable routing and reliable fallback.
- Predictable usage/cost tracking, budget enforcement, and project isolation.
- Production-oriented option: stateless instances + Postgres + Redis.

## Non-goals (initially)

- Microservices, control-plane/data-plane split as separate deployables.
- Full feature parity with LiteLLM/Portkey/Bifrost.
- Semantic caching, prompt management, MCP gateway, guardrails plugins (post-MVP candidates).
- Claimed distributed HA/consistency before integration tests prove it.

## Deployment modes

### Standalone (default)

- One Go executable (`ai-gateway`).
- Embedded React dashboard (`go:embed`).
- SQLite storage.
- In-memory rate limiting, budget reservation coordination, and optional exact-match cache.
- Local YAML config + env var references.
- Built-in deterministic mock provider.
- Binds `127.0.0.1` by default.
- Single-instance only; distributed guarantees are out of scope.

### Distributed (production option)

- Multiple stateless gateway instances behind a load balancer.
- PostgreSQL for persistent state (projects, keys metadata, usage, budgets, config state, audit logs).
- Redis for distributed rate limits, budget reservation coordination, and shared ephemeral coordination.
- Shared config via declarative config + controlled reload/apply; source of truth documented (config-as-code preferred).
- Centralized observability (OTel traces, Prometheus metrics, structured logs).

## High-level components

```
Clients (SDKs/curl/apps)
        |
        v
+---------------------------+
|  HTTP Server (net/http)   |  auth, request id, validation, limits, timeout, SSE
+---------------------------+
        |
        v
+---------------------------+
|  Gateway Core             |  model alias -> route -> policy/capability/budget checks
+---------------------------+
   |         |          |
   v         v          v
Routing   Policy     Usage/Budget
(engine)  (limits,   (estimate, reserve,
          authz)     settle, record)
   |         |          |
   +----+----+----------+
        |
        v
+---------------------------+
| Provider Adapters         |  openai, anthropic, gemini, ollama, compatible, mock
+---------------------------+
        |
        v
  Upstream provider APIs
```

Supporting modules:
- `config`: load/validate/version/apply/rollback YAML config.
- `storage`: interfaces with `sqlite` and `postgres` implementations + migrations.
- `cache`: opt-in exact-match, project-isolated, deterministic keys.
- `telemetry`: slog, OTel, Prometheus.
- `dashboard`: embedded SPA served by Go.
- `simulator`: deterministic mock scenarios for dev/CI.

## Request lifecycle (chat completions)

1. Accept request, assign request ID, enforce body size/auth/rate limits.
2. Validate JSON and normalize to internal request model.
3. Resolve model alias to route candidates.
4. Filter by capability, project policy, provider health, rate/concurrency, budget headroom.
5. Record explainable routing decision (eligible/excluded + reasons).
6. Estimate max cost and atomically reserve budget (when budgets enabled).
7. Execute upstream attempt with timeout budget; stream SSE events through without full buffering.
8. On retryable failure before any bytes sent to client: retry/fallback per policy (bounded, jittered).
9. Never switch provider after response bytes streamed to client. Never mask interrupted stream as success.
10. Record attempt(s), usage (provider-reported/estimated/unknown/simulated), settle/release budget.
11. Emit metrics/traces/logs (no sensitive payloads by default).

## Provider adapter contract

Each adapter declares capabilities per model (chat, stream, embeddings, tools, parallel tools, structured output, vision, usage reporting, context window). Adapter responsibilities:
- Translate internal request <-> provider request.
- Translate provider response/stream events -> normalized internal/OpenAI-compatible events.
- Classify errors (retryable, rate-limited, auth, bad request, unsupported, ambiguous timeout, partial stream).
- Report usage when available; mark unknown otherwise.

Unsupported parameters: reject or pass-through only when explicitly documented; never silently drop.

## Routing

Strategies (independently testable): priority, round_robin, weighted, least_latency, lowest_cost, health_aware, capability_aware, policy_aware. Selection considers health, capabilities, project restrictions, remaining budget, rate/concurrency headroom, timeout budget.

Unknown price/health: defined explicit behavior (not selected for lowest_cost when price unknown; health unknown treated per config default). No cheap-but-incapable selection.

## Data model (initial)

- `projects`: id, name, limits, budget config, routing/policy refs.
- `api_keys`: id, project_id, prefix, hash, scopes/restrictions, expiry, revoked, last_used.
- `provider_credentials`: encrypted secret refs/blobs (never plaintext in logs/exports).
- `usage_records`: logical request + per-attempt records, tokens, cost minor units, currency, pricing_version, outcome, simulated flag.
- `budget_reservations`: request_id, project/key scope, reserved minor units, state (reserved/settled/released/unresolved), expiry.
- `routing_traces`: request_id, route, strategy, candidates, exclusions, attempts, outcome (no prompt/response by default).
- `config_versions`: version, hash, source, applied_at, status.

SQLite and Postgres implement the same storage interface; differences documented and contract-tested.

## Budget lifecycle

1. Validate eligibility.
2. Estimate max authorized cost (pricing registry; unknown price => configurable safe policy, never zero).
3. Atomically reserve.
4. Execute provider attempt(s); record billable attempts.
5. Settle known actual usage.
6. Release unused reservation.
7. Reconcile unresolved/ambiguous executions (never auto-release as zero cost).

Money uses integer minor units + currency + pricing version.

## Observability

- Structured JSON logs (`slog`) with request/correlation IDs.
- OTel traces for gateway request + upstream attempts.
- Prometheus metrics: latency, TTFT, active requests/streams, errors, retries, circuit state, rate-limit/budget rejects, cache, tokens, storage health. Low-cardinality labels only.
- `/metrics` protected. No pprof publicly by default.

## Security boundaries

- Admin auth separate from inference auth.
- Project isolation enforced in service/storage queries (project-scoped keys/filters).
- Secrets encrypted at rest (master key / external secret manager); redacted exports.
- SSRF/outbound controls for custom endpoints; trusted local allowlist for Ollama.
- Body size limits, timeouts, concurrency limits, backpressure.

## Key decisions (see ADRs)

- ADR-0001: Go modular monolith, single binary.
- ADR-0002: OpenAI-compatible API first.
- ADR-0003: SQLite standalone, Postgres+Redis distributed.
- ADR-0004: Decimal-safe budget accounting with reservation lifecycle.
- ADR-0005: Explainable routing trace as first-class artifact.
