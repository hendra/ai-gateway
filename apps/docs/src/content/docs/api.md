---
title: API
description: OpenAI-compatible and admin API.
---

## Inference (OpenAI-compatible)

- `POST /v1/chat/completions`
- `POST /v1/embeddings`
- `GET /v1/models`

## Usage and traces

- `GET /v1/usage/summary`
- `GET /v1/usage/export?format=json|csv`
- `GET /v1/traces/{id}`

## Admin

Admin endpoints require a configured admin token or admin session.

- `POST /v1/admin/login`
- `POST /v1/admin/logout`
- `GET/POST /v1/admin/projects`
- `GET/POST /v1/admin/keys`
- `POST /v1/admin/keys/{id}/rotate`
- `POST /v1/admin/keys/{id}/revoke`
- `GET/POST /v1/admin/credentials`
- `POST /v1/admin/credentials/{id}/rotate`
- `POST /v1/admin/credentials/{id}/revoke`
- `GET /v1/admin/audit-logs`

## Errors

Errors use an OpenAI-style JSON error object with a gateway error type.
