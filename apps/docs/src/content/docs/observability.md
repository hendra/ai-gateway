---
title: Observability
description: Metrics, traces, logs, and dashboard signals for AI Gateway.
---

AI Gateway exposes basic operational signals for self-hosted deployments.

## Prometheus metrics

The gateway exposes a Prometheus-compatible endpoint at `GET /metrics`.

- When `admin.token` is configured, `/metrics` requires an admin bearer token or valid admin session.
- In localhost-only standalone setups without an admin token, `/metrics` remains available for local development.

Example:

```bash
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/metrics
```

Current metrics include request totals, error totals, and streaming request totals.

## OpenTelemetry traces

OpenTelemetry tracing can be enabled in config:

```yaml
telemetry:
  otel:
    enabled: true
    endpoint: localhost:4318
    insecure: true
    service_name: ai-gateway
```

When enabled, the gateway exports OTLP/HTTP traces. The server creates request spans for chat completions and embeddings. Span attributes avoid prompts, messages, API keys, and authorization headers.

## Logs

The gateway emits structured logs. Do not enable prompt/response body logging in production. Logs should be reviewed for secret redaction before exposing them to shared systems.

## Grafana

A starter Prometheus config and Grafana dashboard are included under `deploy/observability/`.
