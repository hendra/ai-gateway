---
title: Configuration
description: Configure AI Gateway.
---

Configuration is loaded from YAML.

## Key sections

- `server`: host, port, mode, timeouts, limits.
- `storage`: sqlite/postgres DSN and Redis settings.
- `auth`: static API keys for simple deployments.
- `admin`: admin token for admin endpoints.
- `providers`: upstream provider definitions.
- `routes`: named routes and target strategies.
- `budgets`: global/project budget limits.
- `pricing`: model pricing for cost estimation.

## Security notes

- Standalone binds localhost by default.
- Set a strong `admin.token` before exposing admin endpoints.
- Keep provider secrets out of source control.
