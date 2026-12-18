# ADR-0004: Decimal-safe budget accounting with reservation lifecycle

- Status: Accepted
- Date: 2026-06-10

## Context

Budgets must be predictable and safe under concurrency. Provider usage/cost can be unknown, delayed, or ambiguous after timeouts/stream interruption.

## Decision

- Represent money as integer minor units (or equivalent documented decimal-safe type) plus currency and pricing version.
- Use lifecycle: validate -> estimate max cost -> atomically reserve -> execute -> record billable attempts -> settle known actual -> release unused -> reconcile unresolved.
- Unknown price is never treated as zero; policy must be explicit (block or require configured price).
- Ambiguous upstream outcomes are marked unresolved; never auto-release as zero cost.

## Consequences

- Positive: avoids float rounding errors and overspend races.
- Positive: makes uncertainty visible/auditable.
- Negative: more state/complexity; needs reconciliation workflow.
- Follow-up: concurrency and failure-injection tests; clear user-facing docs on hard-enforcement limits.
