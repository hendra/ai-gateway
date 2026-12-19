---
title: Security
description: Security defaults and operator guidance.
---

## Defaults

- No default admin password.
- Provider credentials are encrypted before storage.
- API keys are stored as hashes.
- Admin/metrics endpoints are protected when admin token is configured.
- Request bodies are size-limited.

## Operator responsibilities

- Run behind TLS in production.
- Use strong admin tokens and rotate credentials.
- Restrict network access to Redis/Postgres.
- Review outbound policy before enabling custom provider endpoints.
