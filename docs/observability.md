# Observability

## Logs

- Structured JSON logs via `log/slog`.
- Request logs include request id, method, path, status, and duration.
- Request/response bodies, prompts, provider credentials, and API keys are not logged by the server.

## Metrics (Prometheus)

- Endpoint: `GET /metrics` (Prometheus text format).
- When `admin.token` is configured, `/metrics` requires `Authorization: Bearer <admin token or admin session token>`.
- When no admin token is configured (localhost-only standalone default), `/metrics` is available without auth. Do not expose this setup publicly.
- Metrics are low-cardinality counters (no prompt, key, request id, or user-content labels):
  - `ai_gateway_requests_total`
  - `ai_gateway_request_errors_total`
  - `ai_gateway_stream_requests_total`

Starter assets:
- `deploy/observability/prometheus.yml`
- `deploy/observability/grafana-dashboard.json`

## Traces (OpenTelemetry)

- Tracing is disabled by default.
- Enable with config:

```yaml
telemetry:
  otel:
    enabled: true
    endpoint: localhost:4318   # host:port or http(s)://host:port/path
    insecure: true             # use plaintext HTTP OTLP
    service_name: ai-gateway
```

- If `endpoint` is empty when enabled, `OTEL_EXPORTER_OTLP_ENDPOINT` is used when set, otherwise `localhost:4318`.
- If `service_name` is empty, `OTEL_SERVICE_NAME` is used when set, otherwise `ai-gateway`.
- Exporter: OTLP/HTTP traces.
- Current spans (minimal, no prompt/key payloads):
  - `gateway.chat_completions` (attributes: `ai.model`, `ai.stream`, `ai.provider`, `ai.resolved_model`, `ai.outcome` on success/error paths)
  - `gateway.embeddings` (attributes: `ai.model`, `ai.stream`, `ai.provider`, `ai.resolved_model`, `ai.outcome` on success/error paths)

## Local check

```bash
# Start collector (example)
docker run --rm -p 4318:4318 otel/opentelemetry-collector-contrib:latest

# Enable OTEL in config, start gateway, then send a request
curl -s http://127.0.0.1:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"default","messages":[{"role":"user","content":"hello"}]}'
```

## Limitations

- OTLP metrics export is not wired yet; use Prometheus `/metrics` scraping.
- Span coverage is minimal (request-level). Upstream provider attempt spans and DB/Redis spans are not yet added.
- Do not enable payload logging in production without a redaction/privacy review.
