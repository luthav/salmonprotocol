# Salmon Protocol

A protocol for agentic systems. Workers (clients) self-register their context (MCP
tools + metadata) to a central **Gateway** over WebSocket; the Gateway federates that
context and exposes it to consumers as a dynamic MCP server. Like an "inverted MCP":
employees (workers) apply to a company (gateway), which admits them and routes work.

```
  Consumer  ──MCP Streamable HTTP /mcp──▶  Gateway (Go)  ◀──Salmon/WebSocket /salmon──  Worker (Python)
  (MCP client)                             auth + registry + forward                     tools + tasks
```

- **Worker** (south, per-language library) — connects, authenticates (pluggable:
  ed25519 challenge-response by default, or nonce-bound HS256 JWT), registers tools,
  executes dispatched tasks, streams progress.
- **Gateway** (Go, zero business logic) — auth + dynamic registry + task forwarding.
  Exposes a `Dispatch(alias, tool, input, onProgress)` seam for the north (MCP) layer.
- **Consumer** (north, an MCP client) — reads federated tools/context, decides routing.

See [`docs/superpowers/specs/2026-06-01-salmon-protocol-design.md`](docs/superpowers/specs/2026-06-01-salmon-protocol-design.md)
for the full design and [`docs/superpowers/plans/`](docs/superpowers/plans/) for plans.

## Layout

```
pkg/salmonproto/     Go wire types (envelope + messages)
internal/            Go gateway: auth, registry, session, transport/ws, gateway
cmd/salmon-gateway/  Gateway entrypoint
clients/python/      Python worker library (src/salmon) + examples + tests
clients/typescript/  TypeScript worker library (src) + examples + vitest
tests/integration/   Cross-language e2e (Go gateway ↔ Python & TypeScript workers)
```

## Run the gateway

Build a worker allowlist mapping `worker_id -> base64 ed25519 pubkey`:

```json
{ "wrk_1": "<base64-pubkey>" }
```

```bash
SALMON_ALLOWLIST=workers.allowlist.json ~/.local/go/bin/go run ./cmd/salmon-gateway
# :8080 — south workers at /salmon, north MCP (Streamable HTTP) at /mcp,
#         monitor dashboard at / (+ JSON state at /api/workers)
# (set SALMON_DEBUG=1 to enable /debug/dispatch)
#
# Auth provider (pluggable): SALMON_AUTH=pubkey (default) reads SALMON_ALLOWLIST
# (worker_id -> base64 ed25519 pubkey); SALMON_AUTH=jwt reads SALMON_JWT_SECRETS
# (worker_id -> base64 HS256 secret), worker presents a nonce-bound JWT.
```

Consumers connect to `/mcp` as a normal MCP client: every connected worker's tools
appear as `alias__tool`, worker context is readable as MCP resources
(`salmon://workers`, `salmon://workers/{alias}`), and `tools/list_changed` +
`resources/list_changed` fire as workers join/leave.

## Write a worker

See [`clients/python/examples/echo_worker.py`](clients/python/examples/echo_worker.py):

```python
from salmon.worker import Worker

w = Worker(worker_id="wrk_1", alias="echo-1")

@w.tool(description="Echo text back")
async def echo(text: str) -> dict:
    return {"echo": text}

await w.connect_and_run("ws://127.0.0.1:8080/salmon")
```

TypeScript ([`clients/typescript/examples/echoWorker.ts`](clients/typescript/examples/echoWorker.ts)):

```ts
import { Worker } from "@salmon/client";

const w = new Worker({ workerId: "wrk_ts", alias: "echo-ts" });
w.tool({ name: "echo", description: "Echo text back" }, async (args) => ({ echo: args.text }));
await w.connectAndRun("ws://127.0.0.1:8080/salmon");
```

## Test

```bash
make test        # Go unit + Python unit + cross-language integration
make test-go
make test-py
make test-int
```

## Roadmap

- **M1 — south + foundation** ✅ done: pubkey auth, registration, dispatch +
  streaming progress, dynamic registry, Python worker library, cross-language e2e.
- **M2 — north MCP** ✅ done: Gateway as a federated MCP server (tools + alias
  namespacing + routing + streaming progress relay + dynamic `tools/list_changed`).
- **M3 — context & dynamic** ✅ done: MCP resources for worker context
  (`salmon://workers`, `salmon://workers/{alias}`), `resources/list_changed`,
  server-side heartbeat eviction of unresponsive workers.
