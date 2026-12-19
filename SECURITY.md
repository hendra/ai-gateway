# Security Policy

## Supported versions

This project is in release-candidate stage. Security fixes are prioritized for the latest `main` branch and the latest release candidate.

## Reporting a vulnerability

Do not open a public issue for a suspected security vulnerability.

Report privately to the maintainers through GitHub Security Advisories (preferred) or the repository owner's private contact channel. Include:

- affected version/commit
- impact and attack scenario
- reproduction steps or proof of concept
- any suggested mitigation

We will acknowledge reports as soon as practical and coordinate a fix before public disclosure when possible.

## Security notes

- Standalone mode binds localhost by default.
- Set a strong `admin.token` before exposing admin endpoints.
- Configure credential encryption keys before storing provider credentials.
- Do not expose PostgreSQL/Redis/admin endpoints publicly without network controls.
