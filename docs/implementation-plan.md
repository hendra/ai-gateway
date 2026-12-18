# Implementation Plan

## Current state

- Repository is an empty scaffold (directories only, no commits, no source files).
- No Go module, no config, no tests, no docs besides this Phase 0 set.

## Milestone 1 (Phase 1 / v0.1.0 foundation) - first working slice

Goal: a local gateway that serves OpenAI-compatible chat completions with a deterministic mock provider and real SSE streaming, with tests.

### Acceptance criteria

- `go test ./...` passes.
- `ai-gateway init` creates a minimal config (or documents default path) and `ai-gateway start` runs server.
- `GET /healthz` and `GET /readyz` return expected status.
- `POST /v1/chat/completions` works with `model: "mock"` (no paid creds) for non-streaming JSON.
- `POST /v1/chat/completions` with `stream: true` returns valid SSE (`data: ...`, `data: [DONE]`), handles client disconnect/cancel.
- Basic model alias resolves to provider/model target.
- Request validation returns consistent OpenAI-style error objects.
- Config loaded from YAML with env var substitution and schema validation.
- SQLite initialized with migrations (minimal schema for config/runtime state needed now).
- README quick start includes working local commands/curl.

### Work items

1. **Repo bootstrap**
   - `go.mod`, `Makefile`, `.gitignore`, `README.md`, `LICENSE` (Apache-2.0), basic `configs/config.example.yaml`.
   - `cmd/ai-gateway/main.go` with Cobra (`init`, `start`, `version`).

2. **Config**
   - YAML loader + env substitution + validation + defaults.
   - Minimal schema: server, storage(sqlite path), providers, routes/model aliases, logging.

3. **HTTP server**
   - `net/http` + chi (only if needed; start with std mux/chi decision recorded).
   - Middleware: request ID, recover, logging, timeout, body limit, CORS deny-by-default.
   - Graceful shutdown.

4. **Provider interface + mock provider**
   - Internal request/response/stream event types.
   - Capability descriptor.
   - Deterministic mock scenarios: success, streaming_success, error, timeout (minimal set first).

5. **OpenAI-compatible chat completions**
   - Handler: parse/validate, resolve alias/route, call provider, normalize response.
   - Streaming: proper SSE framing, flush, context cancel, client disconnect, no buffering full response.
   - Error mapping to consistent JSON error.

6. **OpenAI-compatible adapter (basic) + compatible endpoint config**
   - Request/response translation for chat completions.
   - Auth header handling (from config secret ref, not logged).

7. **Storage (SQLite)**
   - Migration runner (Goose) and initial migration.
   - Keep schema minimal; only what Phase 1 needs.

8. **Tests**
   - Unit: config validation, alias resolution, error mapping, mock provider.
   - Contract: chat completion JSON and SSE fixtures.
   - Integration: HTTP server end-to-end with mock provider.
   - Race check for concurrency-sensitive packages.

9. **Docs**
   - README quick start, config example, API example, limitations.

### Risks to handle in Milestone 1

- SSE fragmentation/cancel leaks: use context and flush correctly; test disconnect.
- No silent param drops: document supported params; reject/ignore only per explicit policy.
- Secret handling: env refs only; redact in logs.

### Out of scope for Milestone 1

- Admin UI, auth, projects/keys, budgets, rate limiting, distributed mode.
- Anthropic/Gemini/Ollama adapters (Phase 2).
- Full embeddings implementation beyond stub/plan (can add minimal if cheap).

## Milestone 2 (Phase 2)

- Add Anthropic/Gemini/Ollama adapters.
- Routing strategies + fallback + circuit breaker + retries.
- Explainable routing trace model and storage.
- Failure-injection tests using mock scenarios.

## Milestone 3 (Phase 3)

- Admin auth, projects, virtual keys, credential encryption.
- Usage records, pricing registry, budget reserve/settle.
- Local rate limits.

## Milestone sequencing notes

- Build vertical slices that are runnable and tested.
- Prefer stdlib `net/http` first; add chi only with clear need.
- Do not add Postgres/Redis until standalone slice is stable.
- Do not add dashboard until API/auth model is stable enough to avoid churn.
