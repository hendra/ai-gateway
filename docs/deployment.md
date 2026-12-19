# Deployment Guide (v0.1.0-rc.1)

## Modes

### Standalone (single instance)

- `server.mode: standalone`
- `storage.driver: sqlite`
- default bind: `127.0.0.1` (set `0.0.0.0` inside container)
- no Redis required
- best for local/dev/single-node demo

### Distributed (multi-instance)

- `server.mode: distributed`
- `storage.driver: postgres`
- configure Redis for distributed rate/concurrency limiting
- use shared secrets/config across instances
- validate with real Postgres/Redis before production

## Container

The Docker image runs:

```text
ai-gateway start --config /app/config.yaml
```

`/app/config.yaml` defaults to `configs/config.container.yaml` (mock provider, port 8080, SQLite at `/app/data/ai-gateway.db`).

## Secure mock-provider demo config

```yaml
server:
  host: 0.0.0.0
  port: 8080
  mode: standalone
admin:
  token: ${AI_GATEWAY_ADMIN_TOKEN}
storage:
  driver: sqlite
  dsn: /app/data/ai-gateway.db
providers:
  mock:
    type: mock
    model: mock-model
routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model
```

## Environment variables / secrets

- `AI_GATEWAY_ADMIN_TOKEN`: admin token for `/v1/admin/*` and protected `/metrics`.
- `AI_GATEWAY_MASTER_KEY`: credential encryption key (required when storing provider credentials).
- `DATABASE_URL` / Postgres DSN secret: for distributed mode.
- `REDIS_ADDR` / `REDIS_PASSWORD`: for distributed mode.
- Provider API keys (only when configured): e.g. `OPENAI_API_KEY`.

Do not commit secrets. Use platform secret injection.

## Health checks

- `GET /healthz` (liveness)
- `GET /readyz` (readiness)

## Rollback

- Redeploy previous known-good image tag.
- Restore previous config/secrets.
- For SQLite, restore volume snapshot/backup if needed.
- For Postgres, back up before upgrades; test migrations in staging.
