# Northflank Sandbox Deployment Prep

This repo is not automatically deployed. These notes prepare a manual Northflank sandbox deployment.

## Image

Build from the repo root Dockerfile:

```bash
docker build -t ai-gateway:local .
```

The container starts the gateway with:

```text
ai-gateway start --config /app/config.yaml
```

## Required config

Mount or provide a config file at `/app/config.yaml`. At minimum set:

- `server.host: 0.0.0.0` (container)
- `server.port: 8080`
- `storage.driver`: `sqlite` for single instance sandbox, or `postgres` for distributed
- `storage.dsn`: SQLite path or Postgres DSN
- `admin.token`: strong admin token (required for admin endpoints)

For Postgres+Redis mode also set:

- `storage.redis_addr` (or equivalent config field used by the runtime)
- Redis credentials if used

## Health check

- HTTP path: `/healthz`
- Port: `8080`

## Security notes

- Do not expose admin token in client-side code.
- Keep `/metrics` protected by admin token in production.
- Bind public ingress only to the gateway port; do not expose Redis/Postgres publicly.
- Use secrets manager/env injection for provider credentials and admin token.

## Status

This is preparation only. No Northflank resources were provisioned from this environment.
