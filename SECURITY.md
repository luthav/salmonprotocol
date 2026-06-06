# Security Policy

## Supported versions

Salmon Protocol is pre-1.0. Security fixes are applied to the latest `main`.

## Reporting a vulnerability

**Please do not open a public issue for security vulnerabilities.**

Instead, report privately via GitHub's [private vulnerability reporting](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability)
("Report a vulnerability" under the repository's **Security** tab), or email the maintainer.

Please include:

- A description of the issue and its impact.
- Steps to reproduce (proof of concept if possible).
- Affected component (gateway, Python client, TypeScript client) and version/commit.

We aim to acknowledge reports within a few days and to coordinate a fix and disclosure timeline
with you.

## Security model notes

- **Authentication** is per-worker and bound to a per-connection random nonce (replay-resistant)
  for both the ed25519 and JWT providers. Private keys / shared secrets never transit the wire in
  cleartext.
- The **north `/mcp` endpoint and the monitor** are not authenticated by default. In production,
  place the gateway behind a reverse proxy / network policy, enable `SALMON_MONITOR_TOKEN`, and
  consider TLS / mTLS (`SALMON_TLS_*`, `SALMON_CLIENT_CA`).
- Worker credentials are loaded from a file and can be rotated with `SIGHUP`.
- Treat allowlist/secret files as sensitive; do not commit real credentials. Example files use
  placeholders only.
