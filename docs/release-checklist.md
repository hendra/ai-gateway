# Release Checklist

Use this checklist before tagging a release. Mark items as verified only with evidence (command/output/CI link).

## Code quality

- [x] `go fmt ./...` clean (verified locally 2026-12-19)
- [x] `go vet ./...` clean (`CGO_ENABLED=0 go vet ./...`, 2026-12-19)
- [x] `go test ./...` passes (`CGO_ENABLED=0 go test ./... -count=1`, 2026-12-19)
- [x] `go test -race ./...` passes for concurrency-sensitive packages (`CGO_ENABLED=1 go test -race ./internal/... ./tests -count=1`, 2026-12-19)
- [ ] Lint passes (golangci-lint not configured in repo)
- [x] Frontend unit tests/build pass (`bun test src/utils.test.ts`, `bun run build` in `apps/dashboard`, verified 2026-12-19)
- [x] E2E/smoke tests pass for release scope (`scripts/dashboard-e2e.sh`, `scripts/dashboard-e2e-interactive.sh`, `scripts/examples-smoke.sh` verified 2026-12-19)

## Security

- [ ] Threat model reviewed for changes
- [ ] Auth/authz tests pass (including cross-project isolation when applicable)
- [ ] No secrets in logs/exports/metrics/errors
- [ ] Config validation covers new fields
- [ ] SSRF/outbound endpoint protections verified (when applicable)
- [ ] Dependency audit clean or findings triaged
- [ ] Container scan clean or findings triaged (when image released)
- [ ] Secret scan clean
- [ ] No default admin password; standalone binds localhost by default

## Functionality

- [ ] Acceptance criteria for milestone met
- [ ] OpenAI-compatible behavior verified by contract tests for supported scope
- [ ] Streaming cancel/disconnect behavior verified
- [ ] Error mapping verified
- [ ] Budget/rate-limit behavior verified (when applicable)
- [ ] Migration up/down or forward-safe path verified (when schema changes)

## Documentation

- [x] README quick start/config examples aligned with implemented standalone flow (local smoke verified 2026-12-19; full clean-machine quickstart not separately re-run this session)
- [x] Config examples updated (`configs/config.example.yaml`, container config present)
- [x] API examples updated (`examples/`, docs site)
- [ ] Compatibility matrix updated (no dedicated matrix doc; provider support documented across README/docs)
- [x] Known limitations documented (README + docs/execution-status.md)
- [x] Changelog updated (`CHANGELOG.md`)
- [x] Roadmap/status updated (`docs/roadmap.md`, `docs/execution-status.md`)

## Release artifacts

- [ ] Version/tag follows semver
- [ ] Cross-platform binaries build (supported targets)
- [ ] Docker multi-arch image builds (when applicable)
- [ ] Checksums generated
- [ ] SBOM/provenance generated (when configured)
- [ ] Release notes include verified changes and limitations

## Operational safety

- [ ] No destructive migration without explicit approval and recovery plan
- [ ] Backup/restore notes updated for schema changes
- [ ] Rollback/config rollback path verified (when applicable)
