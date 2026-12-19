---
title: Deployment
description: Deploy AI Gateway.
---

## Docker

Use the provided `Dockerfile` and `configs/config.container.yaml`.

```bash
docker build -t ai-gateway:local .
docker run --rm -p 127.0.0.1:8080:8080 -v $(pwd)/configs/config.container.yaml:/app/config.yaml:ro ai-gateway:local
```

## Northflank

See `deploy/northflank/README.md` for sandbox deployment preparation.

## Distributed mode

Use PostgreSQL for durable state and Redis for distributed limits. Validate multi-instance behavior with integration tests before production claims.
