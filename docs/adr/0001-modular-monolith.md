# ADR-0001: Modular monolith in Go

- Status: Accepted
- Date: 2026-06-10

## Context

The project must be simple to run locally, easy to self-host, and maintainable by a small team while supporting production-oriented deployment later.

## Decision

Build `ai-gateway` as a modular monolith in Go. Use clear internal packages (`config`, `gateway`, `providers`, `routing`, `storage`, etc.) with explicit interfaces at real boundaries (storage, provider adapters). Do not introduce microservices.

## Consequences

- Positive: simple deployment/debugging, low latency, easy single-binary distribution.
- Positive: internal boundaries can evolve without network/service overhead.
- Negative: requires discipline to avoid package tangling.
- Follow-up: add integration tests at package boundaries; split only if real scale/ownership pressure exists.
