---
title: Getting Started
description: Run AI Gateway locally.
---

## Prerequisites

- Go 1.26+
- Docker (optional)

## Run locally

```bash
go run ./cmd/ai-gateway start --config configs/config.example.yaml
```

The server binds to `127.0.0.1:8080` by default.

## Health check

```bash
curl http://127.0.0.1:8080/healthz
```

## Docker

```bash
docker build -t ai-gateway:local .
docker run --rm -p 127.0.0.1:8080:8080 ai-gateway:local
```

Use `configs/config.container.yaml` as the default container config (binds `0.0.0.0`).
