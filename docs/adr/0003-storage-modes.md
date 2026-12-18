# ADR-0003: SQLite standalone, Postgres + Redis distributed

- Status: Accepted
- Date: 2026-06-10

## Context

The gateway must run with minimal setup locally but support multi-instance production deployment.

## Decision

- Standalone mode: SQLite for persistence, in-memory rate limit/cache/budget coordination (single instance).
- Distributed mode: PostgreSQL for durable state, Redis for atomic distributed rate limiting and coordination.
- Storage access goes through explicit interfaces; SQLite/Postgres have separate migrations and contract tests.

## Consequences

- Positive: zero-dependency local start; clear production path.
- Negative: two storage backends increase test surface.
- Negative: semantics differ (locking/concurrency); must not be assumed identical.
- Follow-up: document mode limits; no distributed consistency claims without integration tests.
