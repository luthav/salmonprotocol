# Client Concepts

Everything a worker client does, independent of language.

## Identity & keys

A worker is identified by a `worker_id` it chooses, but its **real identity is its keypair**. The
gateway holds an allowlist mapping `worker_id → public key`; only a worker that can prove possession
of the matching private key is admitted.

- **ed25519** (default): generate a keypair; the gateway stores the public key, the worker keeps the
  private key (a 32-byte seed). The private key never leaves the worker.
- **JWT** (optional): the worker and gateway share an HMAC secret; the worker presents a short-lived
  token instead of a signature.

## Connection lifecycle

```
CONNECTING ─▶ AUTHENTICATING ─▶ ADMISSION ─▶ ACTIVE ─▶ DRAINING ─▶ CLOSED
```

1. **CONNECTING** — open a WebSocket to `/salmon` with subprotocol `salmon.v1`.
2. **AUTHENTICATING** — the gateway sends a random nonce; the worker proves identity by signing it
   (ed25519) or returning a nonce-bound JWT. Replay-resistant because the nonce is per-connection.
3. **ADMISSION** — the worker sends its registration (spec + tools). The gateway admits or rejects.
4. **ACTIVE** — the worker receives task dispatches, streams progress, returns results, and answers
   pings.
5. **DRAINING / CLOSED** — on disconnect the gateway releases the worker and notifies consumers.

The client libraries run this whole handshake for you in a single `connectAndRun(url)` call.

## Tools (your context)

A tool is a named capability with a JSON-Schema input. Tools are declared at registration; consumers
discover them via the `get_connected_workers` meta-tool and invoke them with `invoke_worker`
(`{ worker, tool, input }`). A worker may declare many tools.

A tool handler receives the validated-by-you arguments and a **task context** it can use to stream
progress. It returns a JSON-serializable result.

## Worker metadata

| Field | Meaning |
|-------|---------|
| `id` | Worker id (must match an allowlist entry) |
| `alias` | Unique routing name; consumers target it via `invoke_worker` |
| `version` | Free-form worker version string |
| `tags` | Labels for discovery (e.g. `nlp`, `gpu`) |
| `max_concurrency` | Max simultaneous tasks; the gateway returns `NO_CAPACITY` beyond it |
| `cost_hint` | Relative cost signal for consumer-side routing |

## Tasks

The gateway dispatches one task at a time per call. A task carries a `task_id`, the tool name, and
the input object. The worker may:

- emit zero or more **progress** updates (`progress` ∈ [0,1], optional `total`/`message`);
- return a **result** (any JSON), or
- return an **error** with a code (`TOOL_ERROR`, `BAD_INPUT`, `TIMEOUT`, `CANCELLED`, `INTERNAL`).

## Cancellation

If the consumer's call times out or is cancelled, the gateway sends `task.cancel`. A well-behaved
client aborts the running handler and reports `CANCELLED`. The reference clients expose this through
an abort signal / cancellation on the task context.

## Concurrency & backpressure

The gateway enforces your declared `max_concurrency`. Set it to the number of tasks your worker can
genuinely run in parallel; excess calls fail fast with `NO_CAPACITY` rather than queueing.

## Errors you'll see

| Code | When |
|------|------|
| `AUTH_FAILED` | Signature/identity rejected at handshake |
| `ALIAS_TAKEN` | Another worker already uses that alias |
| `VERSION_UNSUPPORTED` | Gateway doesn't speak your proto version |
| `NO_CAPACITY` | Worker is at `max_concurrency` |
| `WORKER_UNAVAILABLE` | Worker vanished between listing and the call |
