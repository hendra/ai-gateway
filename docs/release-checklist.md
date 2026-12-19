# Release Checklist

Use this checklist before tagging a release. Mark items as verified only with evidence (command/output/CI link).

## Code quality

- [x] `go fmt ./...` clean (`gofmt -l` no output, 2026-12-19)
- [x] `go vet ./...` clean (`CGO_ENABLED=1 go vet ./...`, 2026-12-19)
- [x] `go test ./...` passes (`CGO_ENABLED=1 go test ./... -count=1`, 2026-12-19)
- [x] `go test -race ./...` passes (`CGO_ENABLED=1 go test -race ./... -count=1` with Postgres/Redis env, 2026-12-19)
- [ ] Lint passes (no golangci-lint config in repo; `go vet` + `gofmt` + `govulncheck` passed)
- [x] Frontend unit tests/build pass (`bun test src/utils.test.ts` 4/4, `bunx tsc --noEmit`, `bun run build` in `apps/dashboard`, 2026-12-19)
- [x] E2E/smoke tests pass for release scope (`scripts/dashboard-e2e.sh`, `scripts/dashboard-e2e-interactive.sh`, `scripts/examples-smoke.sh`, Docker runtime smoke, 2026-12-19)

## Security

- [x] Threat model reviewed for changes (see `docs/threat-model.md`, `docs/final-audit.md`)
- [x] Auth/authz tests pass (including cross-project isolation; global key denied for project-scoped usage/traces)
- [x] No secrets in logs/exports/metrics/errors (request log fields limited; credential APIs return metadata only; metrics low-cardinality)
- [x] Config validation covers new/critical fields (provider base URL validation, budget/telemetry/storage/mode validation)
- [x] SSRF/outbound endpoint protections verified (netguard blocks private/link-local/metadata, redirect disabled, DNS resolve-then-dial)
- [x] Dependency audit clean or findings triaged (`govulncheck ./...` -> no vulnerabilities found, 2026-12-19)
- [ ] Container scan clean or findings triaged (no external container scanner run; Docker build/smoke passed)
- [ ] Secret scan clean (no dedicated secret scanner run in this session)
- [x] No default admin password; standalone binds localhost by default

## Functionality

- [x] Acceptance criteria for current release-candidate scope met (local evidence)
- [x] OpenAI-compatible behavior verified by contract tests for supported scope (chat, embeddings, models, error/trace paths)
- [x] Streaming cancel/disconnect behavior covered by tests/code path (context cancellation; stream settle conservative)
- [x] Error mapping verified (invalid request, auth, budget, provider errors)
- [x] Budget/rate-limit behavior verified (reserve/settle/release, unknown-cost conservative settle, Postgres multi-instance budget atomicity, Redis limiter integration)
- [x] Migration up/down or forward-safe path verified (SQLite goose-style migrations applied on startup; Postgres migrations present/tested by contract tests)

## Documentation

- [x] README quick start/config examples aligned (includes container config note)
- [x] Config examples updated (`configs/config.example.yaml`, `configs/config.container.yaml`)
- [x] API examples updated (`examples/`, docs site)
- [ ] Compatibility matrix updated (no dedicated matrix doc; supported scope documented in README/docs)
- [x] Known limitations documented (README + docs/execution-status.md + docs/final-audit.md)
- [x] Changelog updated (`CHANGELOG.md`)
- [x] Roadmap/status updated (`docs/roadmap.md`, `docs/execution-status.md`, `docs/release-readiness.md`)

## Release artifacts

- [ ] Version/tag follows semver (no tag created)
- [x] Cross-platform binaries build (linux/darwin/windows amd64+arm64 via GoReleaser snapshot and manual go build)
- [x] Docker image builds (local `ai-gateway:rc-test`; runtime smoke passed)
- [x] Checksums generated (`dist/checksums.txt` from GoReleaser snapshot)
- [x] SBOMs generated locally (6 SBOMs from GoReleaser snapshot + syft); provenance not generated locally
- [ ] Release notes include verified changes and limitations (prepare from changelog/readiness before tag)

## Operational safety

- [ ] No destructive migration without explicit approval and recovery plan (no destructive migration performed)
- [ ] Backup/restore notes updated for schema changes (basic ops notes exist; no full drill evidence)
- [ ] Rollback/config rollback path verified (not platform-verified)
