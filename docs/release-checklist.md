# Release Checklist

Use this checklist before tagging a release. Mark items as verified only with evidence (command/output/CI link).

## Code quality

- [ ] `go fmt ./...` clean
- [ ] `go vet ./...` clean
- [ ] `go test ./...` passes
- [ ] `go test -race ./...` passes for concurrency-sensitive packages
- [ ] Lint passes (golangci-lint when configured)
- [ ] Frontend typecheck/lint/tests pass (when dashboard exists)
- [ ] E2E/smoke tests pass for release scope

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

- [ ] README quick start works
- [ ] Config examples updated
- [ ] API examples updated
- [ ] Compatibility matrix updated
- [ ] Known limitations documented
- [ ] Changelog updated
- [ ] Roadmap/status updated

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
