# Contributing

## Before you start

- Read `README.md`, `docs/architecture.md`, and `docs/threat-model.md`.
- Keep changes small, testable, and consistent with the existing Go modular-monolith structure.
- Do not add unrelated features in a release-candidate fix.

## Local development

```bash
make fmt
make test
make build
```

For frontend/dashboard work:

```bash
cd apps/dashboard
bun install
bun run lint
bun test src/utils.test.ts
bun run build
```

## Verification

Run relevant checks before opening a PR:

- `go fmt ./...`
- `go vet ./...`
- `go test ./...`
- `go test -race ./...` for concurrency-sensitive changes
- integration tests with real Postgres/Redis when applicable
- `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`

## Pull requests

- Describe the problem, root cause, and verification evidence.
- Include tests for bug fixes and security-sensitive changes.
- Do not commit secrets, generated binaries, `dist/` artifacts, or local databases.
- Preserve unrelated user changes.
