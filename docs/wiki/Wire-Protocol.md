# Wire Protocol Reference

Salmon's south side (worker ↔ gateway) is JSON frames over a WebSocket with subprotocol
`salmon.v1`. This is the contract every client implements. The authoritative Go types are in
[`pkg/salmonproto`](../../pkg/salmonproto).

## Envelope

Every message is one JSON frame:

```json
{ "v": 1, "type": "task.dispatch", "id": "uuid", "corr": "uuid-or-null", "ts": 1730000000, "payload": { } }
```

| Field | Type | Meaning |
|-------|------|---------|
| `v` | int | Protocol version (currently `1`) |
| `type` | string | Message type (below) |
| `id` | string | Unique id for this message |
| `corr` | string? | Id of the message this one responds to (optional) |
| `ts` | int | Unix seconds |
| `payload` | object | Type-specific body |

## Handshake

```
worker → conn.hello       { worker_id, alias, pubkey, proto_versions: [1] }
gateway→ conn.challenge    { nonce, server_versions: [1] }
worker → conn.auth         { signature }        # ed25519 sig of nonce, OR a nonce-bound JWT
gateway→ conn.welcome      { session_id, heartbeat_interval_s }
        | conn.reject       { code, reason }

worker → worker.register   { worker: {...}, tools: [ { name, description, inputSchema } ] }
gateway→ worker.welcome    { }
        | worker.reject     { code, reason }
```

- `pubkey` is the base64 raw ed25519 public key.
- `signature` is the base64 ed25519 signature over the **raw decoded nonce bytes**. For the JWT
  provider, send the JWT string here; its `nonce` claim must equal the base64 nonce and `sub` the
  worker id.

## Active phase

```
gateway→ task.dispatch     { task_id, tool, input, progress_token? }
worker → task.progress     { task_id, progress, total?, message? }   # zero or more
worker → task.result       { task_id, result }                       # JSON result
        | task.error        { task_id, code, message, data? }
gateway→ task.cancel       { task_id, reason }

gateway→ sys.ping          { }     worker → sys.pong { }
```

The transport also uses native WebSocket ping/pong for liveness; `sys.ping/pong` is an
application-level complement.

## Runtime update

A worker may change its tools/spec while connected:

```
worker → worker.update     { worker: {...}, tools: [...] }   # same shape as worker.register
```

The gateway updates its registry and emits `tools/list_changed` + `resources/list_changed` north.

## Message types

`conn.hello` · `conn.challenge` · `conn.auth` · `conn.welcome` · `conn.reject` ·
`worker.register` · `worker.welcome` · `worker.reject` · `worker.update` · `worker.goodbye` ·
`task.dispatch` · `task.progress` · `task.result` · `task.error` · `task.cancel` ·
`sys.ping` · `sys.pong` · `sys.error`

## Codes

- **Reject:** `AUTH_FAILED`, `UNKNOWN_WORKER`, `BAD_SIGNATURE`, `VERSION_UNSUPPORTED`, `ALIAS_TAKEN`
- **Task error:** `TIMEOUT`, `TOOL_ERROR`, `CANCELLED`, `BAD_INPUT`, `INTERNAL`
- **Dispatch (north-facing):** `NO_CAPACITY`, `WORKER_UNAVAILABLE`

## North MCP surface (consumer side)

The gateway exposes two complementary surfaces to MCP consumers:

- **Federated tools** — each worker tool as `alias__tool` (dynamic; `tools/list_changed` on
  join/leave). Native tool-calling with the worker's real input schema.
- **Fixed meta-tools** (always present, independent of worker count):
  - `get_connected_workers` — discover workers + their tools and input schemas.
  - `invoke_worker` `{ worker, tool, input }` — call one tool on one worker.
  - `invoke_workers` `{ calls: [{ worker, tool, input }] }` — fan-out to many workers in parallel;
    returns one `{ worker, tool, ok, result | error }` per call (a failure doesn't abort the batch).

Use federated tools for ergonomic single-capability calls; use the meta-tools for discovery,
explicit routing, and parallel/broadcast orchestration that a per-tool call can't express.

## Limits

- Max WebSocket message size: **4 MiB**.
- Tool names are namespaced north as `alias__tool`; aliases must be unique per gateway.
