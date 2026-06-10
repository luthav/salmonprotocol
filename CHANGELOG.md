# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-06-10

First public release.

Package names: the Python client is published as **`salmon-protocol`** (imported as `salmon`),
the TypeScript client as **`@salmonprotocol/client`**.

### Added
- **Gateway (Go)** — south WebSocket endpoint (`/salmon`) with ed25519 challenge-response auth,
  worker admission, a dynamic registry, RPC task dispatch with streaming progress, and heartbeat
  eviction.
- **North MCP server** (`/mcp`, Streamable HTTP) — the gateway exposes connected workers to MCP
  consumers via a fixed set of meta-tools (`get_connected_workers`, `invoke_worker`, and
  `invoke_workers` parallel fan-out) plus worker-context resources (`salmon://workers`,
  `salmon://workers/{alias}`) with live `resources/list_changed`, and relays task progress.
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
- **Project tooling** — golangci-lint + ruff linting (in CI and `make lint`), Dependabot for all
  ecosystems, and a tag-triggered release workflow that publishes multi-platform binaries
  (`salmon-gateway`, `salmon-keygen`) and a multi-arch Docker image to
  `ghcr.io/luthav/salmonprotocol`.
- Design spec and implementation plans under `docs/superpowers/`.

[Unreleased]: https://github.com/luthav/salmonprotocol/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/luthav/salmonprotocol/releases/tag/v0.1.0
