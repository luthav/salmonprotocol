# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-06-06

First public release.

### Added
- **Gateway (Go)** — south WebSocket endpoint (`/salmon`) with ed25519 challenge-response auth,
  worker admission, a dynamic registry, RPC task dispatch with streaming progress, and heartbeat
  eviction.
- **North MCP federation** (`/mcp`, Streamable HTTP) — the gateway exposes connected workers as a
  single dynamic MCP server: tools as `alias__tool`, worker context as resources
  (`salmon://workers`, `salmon://workers/{alias}`), with live `tools/list_changed` and
  `resources/list_changed`, plus progress relay.
- **Pluggable auth** — ed25519 (default) and nonce-bound HS256 JWT providers, reloadable via SIGHUP;
  optional TLS / mutual TLS.
- **Reliability** — `max_concurrency` enforcement (`NO_CAPACITY`), `worker.update` at runtime,
  per-task timeout, task cancellation propagation, WebSocket read limits, proto-version negotiation,
  structured tool errors.
- **Operations** — graceful shutdown, `/healthz`, Prometheus `/metrics`, structured logging,
  connection limits, a read-only monitor dashboard (`/`, `/api/workers`) with optional token auth.
- **Client libraries** — reference workers in **Python** and **TypeScript** (ed25519 + JWT auth,
  tool registration, streaming progress via `TaskContext`, task cancellation).
- **Testing** — Go unit tests (with `-race`), Python and TypeScript unit tests, and cross-language
  end-to-end integration tests (Go gateway ↔ Python & TypeScript workers). CI via GitHub Actions.
- Design spec and implementation plans under `docs/superpowers/`.

[Unreleased]: https://github.com/salmonprotocol/gateway/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/salmonprotocol/gateway/releases/tag/v0.1.0
