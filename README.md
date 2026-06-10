<div align="center">

<img src="assets/app-icon.svg" width="104" alt="Salmon Protocol logo" />

# Salmon Protocol

**A protocol for agentic systems where workers swim upstream to register themselves.**

Workers (clients) self-register their capabilities to a central **Gateway** over WebSocket;
the Gateway federates them and exposes everything to consumers as a single, dynamic **MCP server**.

[![CI](https://github.com/luthav/salmonprotocol/actions/workflows/ci.yml/badge.svg)](https://github.com/luthav/salmonprotocol/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/luthav/salmonprotocol/pkg/salmonproto.svg)](https://pkg.go.dev/github.com/luthav/salmonprotocol/pkg/salmonproto)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/gateway-Go%201.25-00ADD8.svg)](https://go.dev)
[![Clients](https://img.shields.io/badge/clients-Python%20%7C%20TypeScript-3776AB.svg)](#client-libraries)

</div>

---

## What is it?

Salmon is an **"inverted MCP"**. In MCP, a host connects *out* to tool servers. In Salmon, the
**workers connect in** and apply to join — like employees applying to a company. The Gateway
authenticates them, admits or rejects them, holds their context, and forwards work down to them.
The intelligence that decides *which* worker does *what* lives in the consumer (usually an LLM),
not the Gateway — so the Gateway stays pure infrastructure with **zero business logic**.

```
   ┌──────────────┐   MCP / Streamable HTTP   ┌─────────────────────┐   Salmon / WebSocket   ┌───────────┐
   │   Consumer    │◀────── /mcp (north) ─────▶│    Gateway (Go)      │◀──── /salmon (south) ──▶│  Worker    │
   │ (LLM, any MCP │  tools + resources +      │  auth · registry ·   │  ed25519 / JWT auth +   │ (Python or │
   │  client)      │  list_changed (dynamic)   │  forward (no logic)  │  register + run tasks   │  TS lib)   │
   └──────────────┘                           └─────────────────────┘                         └───────────┘
                                                        ▲ many workers, joining & leaving live
```

### Highlights

- 🔌 **Self-registering workers** over WebSocket with a clean lifecycle (auth → admission → active → drain).
- 🔐 **Pluggable auth** — ed25519 challenge-response (default) or nonce-bound HS256 JWT; optional **mTLS**.
- 🧰 **MCP orchestration surface** — the Gateway is an MCP server exposing a fixed set of
  meta-tools regardless of how many workers connect: `get_connected_workers` (discovery),
  `invoke_worker` (single), and `invoke_workers` (parallel scatter-gather). Worker context is
  also published as MCP resources (`salmon://workers`) with live `resources/list_changed`.
- 🌊 **Streaming progress** relayed end-to-end (worker → gateway → MCP `notifications/progress`).
- 🌍 **Polyglot** — reference client libraries in **Python** and **TypeScript**, both interop with the same Go gateway.
- 📊 **Built-in monitor** — read-only dashboard at `/`, JSON at `/api/workers`, Prometheus `/metrics`.
- ✅ **Tested for real** — unit tests + cross-language end-to-end tests (Go gateway ↔ Python & TS workers).

## Table of contents

- [Quick start](#quick-start)
- [Client libraries](#client-libraries)
- [HTTP endpoints](#http-endpoints)
- [Configuration](#configuration)
- [Authentication](#authentication)
- [Monitoring](#monitoring)
- [Project layout](#project-layout)
- [Development & testing](#development--testing)
- [Deployment (Docker)](DEPLOYMENT.md) · [Client Wiki](docs/wiki/Home.md)
- [Roadmap](#roadmap)
- [Contributing](#contributing) · [Security](#security) · [License](#license)

## Quick start

> **Just want to see it run?** With Docker: `docker compose up --build`, then open
> http://localhost:8080/. See [DEPLOYMENT.md](DEPLOYMENT.md) for the full container guide and
> the [client wiki](docs/wiki/Home.md) for building workers in Python or TypeScript.

**Prerequisites:** Go 1.25+, and for clients Python 3.12+ (with [uv](https://docs.astral.sh/uv/)) or Node 20+.

1. Create a worker allowlist mapping `worker_id → base64 ed25519 public key`:

   ```json
   { "wrk_1": "<base64-ed25519-pubkey>" }
   ```

   (See [`workers.allowlist.example.json`](workers.allowlist.example.json). A worker's pubkey is
   printed by the example scripts, or generate one with the client library.)

2. Run the Gateway:

   ```bash
   SALMON_ALLOWLIST=workers.allowlist.json go run ./cmd/salmon-gateway
   # listening on :8080 — south /salmon, north MCP /mcp, monitor /
   ```

3. Start a worker (Python):

   ```bash
   cd clients/python
   SALMON_URL=ws://127.0.0.1:8080/salmon uv run python examples/echo_worker.py
   ```

4. Connect any MCP client to `http://127.0.0.1:8080/mcp` — call `get_connected_workers` to
   discover the worker and its tools, then `invoke_worker` with
   `{ "worker": "echo-1", "tool": "echo", "input": { "text": "hi" } }`.
   Open `http://127.0.0.1:8080/` to watch workers live.

## Client libraries

Workers are written with a per-language library that handles auth, registration, and the task
loop. You define your *context* (tools) and implement the tool logic.

**Python** ([`clients/python`](clients/python)):

```python
from salmon.worker import Worker, TaskContext

w = Worker(worker_id="wrk_1", alias="echo-1")

@w.tool(description="Echo text back")
async def echo(text: str, ctx: TaskContext) -> dict:
    await ctx.progress(0.5, message="working")   # streamed to the consumer
    return {"echo": text}

await w.connect_and_run("ws://127.0.0.1:8080/salmon")
```

**TypeScript** ([`clients/typescript`](clients/typescript)):

```ts
import { Worker } from "@salmonprotocol/client";

const w = new Worker({ workerId: "wrk_1", alias: "echo-1" });
w.tool({ name: "echo", description: "Echo text back" }, async (args, ctx) => {
  await ctx.progress(0.5, { message: "working" });
  return { echo: args.text };
});
await w.connectAndRun("ws://127.0.0.1:8080/salmon");
```

Both speak the identical JSON-over-WebSocket wire protocol, so a client in **any** language can
interoperate — these two are just the reference implementations.

## HTTP endpoints

| Path | Purpose | Auth |
|------|---------|------|
| `/salmon` | South WebSocket — workers connect here | per-worker (ed25519/JWT) |
| `/mcp` | North MCP server (Streamable HTTP) for consumers | — (front with a proxy in prod) |
| `/` | Monitor dashboard (HTML) | optional token |
| `/api/workers` | Monitor JSON state | optional token |
| `/metrics` | Prometheus metrics | optional token |
| `/healthz` | Liveness probe → `ok` | none |
| `/debug/dispatch` | Test-only direct dispatch (when `SALMON_DEBUG=1`) | none |

## Configuration

All configuration is via environment variables on the gateway:

| Variable | Default | Description |
|----------|---------|-------------|
| `SALMON_ADDR` | `:8080` | Listen address |
| `SALMON_AUTH` | `pubkey` | Auth provider: `pubkey` or `jwt` |
| `SALMON_ALLOWLIST` | `workers.allowlist.json` | Pubkey mode: `worker_id → base64 ed25519 pubkey` |
| `SALMON_JWT_SECRETS` | `workers.jwt.json` | JWT mode: `worker_id → base64 HS256 secret` |
| `SALMON_TASK_TIMEOUT` | _(off)_ | Per-task deadline, e.g. `30s`, `2m` |
| `SALMON_MAX_CONNS` | _(unlimited)_ | Cap on concurrent worker connections |
| `SALMON_MONITOR_TOKEN` | _(open)_ | Bearer/`?token=` gate for `/api/workers` & `/metrics` |
| `SALMON_TLS_CERT`, `SALMON_TLS_KEY` | _(plain HTTP)_ | Enable TLS |
| `SALMON_CLIENT_CA` | _(off)_ | Enable mutual TLS (require client cert from this CA) |
| `SALMON_DEBUG` | _(off)_ | Set `1` to expose `/debug/dispatch` |

Send `SIGHUP` to reload the allowlist/secrets without dropping connections.

## Authentication

The `Authenticator` interface is pluggable; two providers ship today, both bound to a per-connection
nonce challenge to prevent replay:

- **`pubkey`** (default) — worker signs the challenge nonce with its ed25519 private key; gateway
  verifies against the allowlisted public key. The private key never leaves the worker.
- **`jwt`** — worker presents an HS256 JWT whose `nonce` claim is bound to the challenge and `sub`
  is its worker id, signed with a shared secret.

Add your own provider by implementing `auth.Authenticator`. **mTLS** can be layered on top via
`SALMON_TLS_*` / `SALMON_CLIENT_CA`.

## Monitoring

Open `http://localhost:8080/` for a live dashboard of connected workers, their tags, tools, and
concurrency. Scrape `http://localhost:8080/metrics` for Prometheus gauges (`salmon_workers`,
`salmon_tools`). Protect both with `SALMON_MONITOR_TOKEN` and pass `?token=…` to the dashboard URL.

## Project layout

```
pkg/salmonproto/        Go wire types (envelope + messages) — the protocol's source of truth
internal/auth/          Authenticator interface + pubkey, JWT, reloadable providers
internal/registry/      Dynamic worker registry with change events
internal/session/       Per-worker task correlation, streaming, concurrency, cancel
internal/transport/ws/  South WebSocket server (handshake, heartbeat, read limits)
internal/north/         North MCP meta-tools + worker-context resources (list_changed, routing)
internal/monitor/       Dashboard + JSON + metrics
internal/gateway/       The wiring seam (admit/release/dispatch) — no business logic
cmd/salmon-gateway/     Gateway entrypoint
cmd/salmon-smoke/       A real MCP client for end-to-end verification
clients/python/         Python worker library + examples + tests
clients/typescript/     TypeScript worker library + examples + vitest
tests/integration/      Cross-language e2e (Go gateway ↔ Python & TypeScript workers)
docs/superpowers/       Design spec + implementation plans
```

## Development & testing

```bash
make test        # Go unit + Python unit + cross-language integration
make test-go     # go test ./... -race
make test-py     # Python unit tests
make test-ts     # TypeScript typecheck + unit tests
make test-int    # cross-language integration (Python & TypeScript workers)
make lint        # go vet + gofmt + ruff

# TypeScript client
cd clients/typescript && npm install && npx vitest run
```

CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs the full matrix (Go with `-race`,
Python, TypeScript, and both integration suites) on every push and PR.

## Roadmap

- **M1 — south + foundation** ✅ pubkey auth, registration, dispatch + streaming, dynamic registry, Python client, e2e.
- **M2 — north MCP** ✅ MCP server exposing fixed meta-tools (`get_connected_workers`, `invoke_worker`, `invoke_workers` fan-out) + routing + progress relay.
- **M3 — context & liveness** ✅ MCP resources, `resources/list_changed`, heartbeat eviction.
- **Hardening** ✅ JWT auth, mTLS, per-task timeout, hard-cancel, structured errors, graceful shutdown, `/healthz`, `/metrics`, monitor, CI, TypeScript client.
- **Next** — `resources/subscribe`, durable queue / clustering, deeper input-schema validation, rate limiting, more language SDKs.

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) and our
[Code of Conduct](CODE_OF_CONDUCT.md). In short: fork, branch, write tests, run `make test`, open a PR.

## Security

Found a vulnerability? Please follow the process in [SECURITY.md](SECURITY.md) — do not open a public issue.

## License

[MIT](LICENSE) © 2026 Vuong Luu and Salmon Protocol contributors.
