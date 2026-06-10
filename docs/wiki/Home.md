# Salmon Protocol — Client Wiki

This wiki documents the **worker client libraries**: how to build a worker, register tools, stream
progress, handle cancellation, and authenticate against the gateway.

## Pages

- **[Client Concepts](Client-Concepts.md)** — the model shared by every language (lifecycle, tools, auth, tasks).
- **[Python Client](Python-Client.md)** — `clients/python`, the reference implementation.
- **[TypeScript Client](TypeScript-Client.md)** — `clients/typescript`.
- **[Writing a New Client](Writing-a-New-Client.md)** — implement Salmon in any language.
- **[Wire Protocol Reference](Wire-Protocol.md)** — the JSON messages on the wire.

## Supported languages

| Language | Package | Status | Source |
|----------|---------|--------|--------|
| Python 3.12+ | `salmon` | ✅ reference | [`clients/python`](../../clients/python) |
| TypeScript / Node 20+ | `@salmonprotocol/client` | ✅ reference | [`clients/typescript`](../../clients/typescript) |
| _your language_ | — | 🙌 contributions welcome | see [Writing a New Client](Writing-a-New-Client.md) |

Because the wire format is plain JSON over WebSocket, **any** language that can open a WebSocket and
parse JSON can be a Salmon worker. The libraries above just make it ergonomic.

## 30-second mental model

> A worker is an employee. It applies to the company (gateway) by connecting and proving its
> identity, then submits its résumé (tools + metadata). If hired, the company lists its skills to
> management (the MCP consumer) and forwards tasks down to it. The worker does the work and reports
> progress and results back up.
