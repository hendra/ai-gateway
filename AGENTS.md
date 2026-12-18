# AI Gateway - Agent Instructions

## Project

`ai-gateway` is an open-source, self-hostable AI gateway. It provides one OpenAI-compatible API in front of multiple LLM providers with routing, reliability controls, usage tracking, budgets, and an embedded dashboard.

## Core rules

- Follow the product spec in the task brief and the global rules in `/home/hendra/.config/agent-rules/AGENTS.md`.
- Keep changes small, verifiable, and consistent with existing structure.
- Prefer the Go standard library when sufficient. Avoid unnecessary dependencies and abstractions.
- Do not clone competitor UI, architecture, or code. No fake benchmarks, no fake analytics, no unverified claims.
- No em dash character (`—`, U+2014) in user-visible text. Use `-`, `:`, `,`, or rewrite.
- Never commit secrets. Never log, export, or return raw provider credentials or full virtual keys after creation.
- Do not claim distributed consistency/high availability without integration tests proving it.
- Do not claim full provider protocol compatibility without contract tests.
- Never mark tests as passed unless they were executed.

## Architecture defaults

- Modular monolith in Go. No microservices.
- Two modes: `standalone` (single binary, SQLite, in-memory limits/cache, no external deps) and `distributed` (Postgres, Redis, multiple stateless instances).
- Standalone binds localhost by default. No default admin password.
- Public inference API is OpenAI-compatible first (`/v1/chat/completions`, `/v1/embeddings`, `/v1/models`).
- Provider adapters are capability-aware; unsupported params are not silently dropped.
- Routing is deterministic where practical and always explainable (request ID + trace).
- Budget accounting uses decimal-safe money representation (integer minor units or documented equivalent). Never treat unknown price as zero.
- Prompt/response payload logging is off by default. Metrics labels must stay low-cardinality (no prompts, keys, request IDs).

## Security defaults

- Validate config and request payloads. Parameterized SQL only.
- Protect admin/metrics/debug endpoints. No public pprof in production by default.
- Custom provider endpoints: validate scheme, restrict redirects, enforce outbound policy, protect metadata endpoints, handle DNS rebinding; allow explicitly trusted local providers (e.g. Ollama) but do not allow arbitrary private-network access by untrusted project users.
- Enforce authz at service and persistence boundaries, not only UI.

## Workflow

For each milestone:
1. Inspect repo and applicable instructions; preserve unrelated changes.
2. Define focused acceptance criteria and risks (security/concurrency).
3. Write failing regression/acceptance tests where appropriate.
4. Implement smallest maintainable solution.
5. Run relevant tests (unit/contract/integration/e2e as applicable) and `go test -race` for concurrency-sensitive packages.
6. Review security/perf impact; update docs.
7. Report: implemented, files changed, decisions, commands run, actual results, findings, limitations, next milestone.

## Verification commands (use as applicable)

- `go fmt ./...`
- `go test ./...`
- `go test -race ./...`
- `go vet ./...`
- `make test` / `make lint` / `make dev` (once Makefile exists)

## Definition of done

A feature is done only when implemented, acceptance criteria met, relevant tests pass, security/concurrency boundaries verified, docs updated, and known limitations disclosed. A release is ready only when release gates are verified.

## Autonomous Execution Policy

- Continue implementing the approved roadmap until all
  mandatory requirements are completed and verified.
- Milestone reports are informational checkpoints,
  not approval requests.
- Automatically proceed to the next incomplete task.
- Make routine engineering decisions independently.
- Maintain progress in docs/execution-status.md.
- Resume from the execution tracker after interruptions.
- When one task is blocked, continue independent tasks.
- Ask the maintainer only when credentials, permissions,
  destructive operations, or essential product decisions
  require their involvement.
- Never claim completion for partial or untested features.
