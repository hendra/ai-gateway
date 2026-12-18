# ADR-0002: OpenAI-compatible API first

- Status: Accepted
- Date: 2026-06-10

## Context

Adoption is highest when existing SDKs work by changing only base URL and API key.

## Decision

Implement OpenAI-compatible inference endpoints first (`/v1/chat/completions`, `/v1/embeddings`, `/v1/models`). Add other APIs (responses/messages/audio/images) only after core behavior is stable and contract-tested.

## Consequences

- Positive: immediate SDK compatibility for many ecosystems.
- Positive: clear contract for normalization and tests.
- Negative: some provider-specific features need explicit extension fields/docs.
- Follow-up: maintain capability/compatibility matrix; do not claim full compatibility without contract tests.
