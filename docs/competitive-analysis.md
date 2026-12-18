# Competitive Analysis

## Status

Phase 0 research summary based on publicly documented product positioning/features (high-level). Claims here are intentionally conservative; verify specifics against official docs before implementing compatibility-sensitive behavior.

## Projects reviewed

| Project | What it is (documented positioning) | Notable strengths | Notable tradeoffs / gaps to verify | License (verify) |
|---|---|---|---|---|
| 9Router | Self-hosted AI router/proxy focused on multi-provider access and routing | Simple routing use case; self-host focus | Verify provider breadth, budget hard-enforcement, distributed mode, contract tests | Verify in repo |
| OmniRoute | Multi-provider AI gateway/router | Multi-provider routing focus | Verify OpenAI-compat depth, streaming/tool-call fidelity, policy/budget semantics | Verify in repo |
| LiteLLM | Popular LLM proxy/gateway with broad provider and API coverage | Very broad provider support, SDK/proxy ecosystem, many integrations | Larger operational/config surface; feature breadth can add complexity; verify minimal single-binary self-host path | Verify in repo |
| Bifrost | High-performance AI gateway/proxy | Performance orientation, gateway features | Verify config-as-code workflow, budget reservation correctness, simulator/testing ergonomics | Verify in repo |
| CLIProxyAPI | CLI/proxy oriented API compatibility layer | Convenient local/proxy workflows | Verify production multi-tenant controls, budgets, observability, security boundaries | Verify in repo |
| Portkey AI Gateway | Commercial/open gateway with platform features | Rich routing/policy/observability/platform features | Managed-platform tilt; verify what is fully self-hostable without external service | Verify in repo |
| Envoy AI Gateway | Envoy-based AI gateway for cloud/Kubernetes environments | Strong cloud-native/K8s alignment, Envoy ecosystem | Heavier operational footprint; not a minimal single-binary local-first tool | Verify in repo |
| Helicone | Observability/platform for LLM apps, gateway/proxy capabilities | Strong observability/analytics workflows | Product scope broader than minimal gateway; verify standalone self-host simplicity and mandatory deps | Verify in repo |

## Common capability patterns (observed across category)

- OpenAI-compatible proxy endpoint for easy SDK adoption.
- Multi-provider routing/fallback.
- Usage/cost tracking and dashboards.
- Rate limiting / key management / project scoping (varies).
- Streaming passthrough or normalization.

## Differentiation for ai-gateway

We do not aim for feature parity. We differentiate by a coherent bundle:

1. **Minimal ops by default**: single Go binary, SQLite, embedded dashboard, no Node/Redis/Postgres required for standalone.
2. **Config as code + safe apply**: validate/plan/apply/rollback, explicit source-of-truth rules.
3. **Explainable routing**: per-request decision trace (eligible/excluded reasons, attempts, outcome), inspectable in dashboard and API.
4. **Reliable budget enforcement**: decimal-safe accounting, reserve/settle/reconcile lifecycle, explicit handling of ambiguous upstream outcomes.
5. **Deterministic provider simulator**: no paid keys needed for dev/CI; failure injection for retries/fallback/streaming/budgets.
6. **Privacy-first defaults**: localhost bind, no default admin password, no prompt/response logging by default, low-cardinality metrics.
7. **Honest compatibility/perf**: capability matrix, contract tests, reproducible benchmarks with documented method.

## Positioning statement

ai-gateway is a lightweight, developer-first, self-hostable AI gateway for teams that want OpenAI-compatible multi-provider routing with predictable costs and clear operational behavior, without running a heavy platform.

## Risks / validation notes

- Category moves fast; re-verify competitor features before making comparative claims in README/docs.
- "No external dependency" and "distributed consistency" claims must match actual mode and tests.
- Performance claims require reproducible benchmark artifacts.
