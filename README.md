# Salmon Protocol

A protocol for agentic systems. Workers (clients) self-register their context (MCP
tools + metadata) to a central **Gateway** over WebSocket; the Gateway federates that
context and exposes it to consumers as a dynamic MCP server. Like an "inverted MCP":
employees (workers) apply to a company (gateway), which admits them and routes work.

- **Worker** (south, has a per-language library) — connects, authenticates (ed25519),
  registers tools, executes dispatched tasks, streams progress.
- **Gateway** (Go, zero business logic) — auth + dynamic registry + forwarding.
- **Consumer** (north, an MCP client) — reads federated tools/context, decides routing.

See [`docs/superpowers/specs/2026-06-01-salmon-protocol-design.md`](docs/superpowers/specs/2026-06-01-salmon-protocol-design.md)
for the full design.

## Status

Milestone **M1** (south + foundation) in progress — see
[`docs/superpowers/plans/`](docs/superpowers/plans/). M2 (north MCP federation) and
M3 (resources + dynamic notifications) follow.
