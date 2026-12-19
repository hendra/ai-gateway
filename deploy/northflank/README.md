# Northflank Deployment Prep (v0.1.0-rc.1)

This repo is not automatically deployed. These notes prepare a manual Northflank deployment. No Northflank resources were provisioned from this environment.

## Container image

- Dockerfile: repository root `Dockerfile`
- Default command: `ai-gateway start --config /app/config.yaml`
- Default container config: `/app/config.yaml` (copied from `configs/config.container.yaml`)
  - binds `0.0.0.0:8080`
  - standalone SQLite at `/app/data/ai-gateway.db`
  - mock provider route (`default`)

Build locally:

```bash
docker build -t ai-gateway:rc-0.1.0 .
```

## Secure mock-provider public demo (recommended first)

Use the default image config. Set only admin token as a secret/env var and mount/override config to set it (or provide a config file with `${AI_GATEWAY_ADMIN_TOKEN}`).

Minimal demo config:

```yaml
server:
  host: 0.0.0.0
  port: 8080
  mode: standalone
storage:
  driver: sqlite
  dsn: /app/data/ai-gateway.db
admin:
  token: ${AI_GATEWAY_ADMIN_TOKEN}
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

Security notes for demo:

- Do not use real provider credentials in the public demo.
- Keep admin token secret.
- Expose only port 8080 publicly; `/metrics` and `/v1/admin/*` require admin token.

## Standalone SQLite (single instance)

- `server.mode: standalone`
- `storage.driver: sqlite`
- `storage.dsn: /app/data/ai-gateway.db` (persistent volume recommended)
- Suitable for demo/single instance only.

## Distributed PostgreSQL + Redis (multi-instance)

- `server.mode: distributed`
- `storage.driver: postgres`
- `storage.dsn: ${DATABASE_URL}` (or explicit DSN secret)
- `storage.redis_addr: ${REDIS_ADDR}`
- `storage.redis_password: ${REDIS_PASSWORD}` (if needed)
- `storage.redis_db: 0` (or as configured)
- Use shared Postgres and Redis services; do not expose them publicly.

Example env vars (set as secrets):

- `AI_GATEWAY_ADMIN_TOKEN`
- `AI_GATEWAY_MASTER_KEY` (required for encrypted provider credentials)
- `DATABASE_URL`
- `REDIS_ADDR`
- `REDIS_PASSWORD` (optional)
- provider keys (`OPENAI_API_KEY`, etc.) only when needed

## Health checks

- HTTP: `GET /healthz` on port `8080` (liveness/basic health)
- Ready: `GET /readyz` on port `8080`
- Expected response: `{"status":"ok"}` / `{"status":"ready"}`

## Rollback

- Keep previous image tag available (for example `v0.1.0-rc.1` and prior known-good tag).
- Roll back by redeploying previous image tag in Northflank.
- Config rollback: restore previous config/secret values; restart service.
- SQLite standalone rollback: restore volume snapshot/backup before redeploy if schema/data changed.
- Postgres: take backup before upgrade; migrations are forward-safe on startup but validate in staging before production.

## Manifest template

`deploy/northflank/ai-gateway.service.json` is a minimal template (image path, port 8080, `/healthz` health check). Review and adjust plan/resources/secrets before use.
