# ADR-0005: Explainable routing trace

- Status: Accepted
- Date: 2026-06-10

## Context

Users need to trust and debug routing/fallback/budget decisions. "Magic" routing makes failures opaque.

## Decision

Every logical request gets a request ID and a routing trace capturing: requested alias, strategy, candidates, eligible/excluded with reasons, selected target, attempts (provider/model/status/reason/latency), retries/fallbacks, estimated cost, final outcome. Traces are inspectable in API/dashboard (authorized) and used by simulator tests.

## Consequences

- Positive: debuggability, trust, supportability.
- Positive: enables deterministic simulation and regression tests.
- Negative: extra storage/write path; must be bounded.
- Follow-up: do not store prompts/responses by default; protect trace access; define retention.
