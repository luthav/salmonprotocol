# Writing a New Client

Salmon's wire format is plain JSON over WebSocket, so you can implement a worker in any language.
Use the Python and TypeScript clients as references and the [Wire Protocol](Wire-Protocol.md) as the
spec.

## What you need to implement

1. **A keypair / credential**
   - ed25519: generate a keypair; expose the raw public key (base64) and be able to sign 32 bytes.
   - or JWT: HMAC-SHA256 sign a `{ sub, nonce, exp }` payload with a shared secret.

2. **A WebSocket transport** that connects with subprotocol `salmon.v1` and can send/receive JSON
   envelopes.

3. **The handshake** (see Wire Protocol): hello → challenge → auth → welcome, then register →
   worker.welcome.

4. **The serve loop**: read frames; on `task.dispatch` run the tool and reply with `task.progress*`
   then `task.result`/`task.error`; on `task.cancel` abort the running task; on `sys.ping` reply
   `sys.pong`.

## Recommended structure (mirror the references)

```
protocol   — message-type constants + envelope (de)serialization
auth       — keypair: generate / fromSeed / publicKey / sign  (+ optional JWT minting)
transport  — WebSocket wrapper: send(type,payload) / recv() -> envelope
worker     — Worker: tool registration, handshake, serve loop, task context (progress + cancel)
examples   — a runnable echo worker
test       — at least auth round-trip + a dispatch→result unit test
```

## Implementation checklist

- [ ] Generate ed25519 keypair; `publicKeyB64` is 32 raw bytes, base64-encoded.
- [ ] Sign the **raw decoded nonce** (not the base64 string).
- [ ] Send `proto_versions: [1]`; handle `conn.reject` / `worker.reject`.
- [ ] Build each tool's `inputSchema` as a JSON-Schema object of type `object`.
- [ ] Run tools concurrently up to `max_concurrency`; track them by `task_id` for cancellation.
- [ ] Serialize results as JSON; map exceptions to `task.error` codes.
- [ ] Reply to `sys.ping` and rely on native WS ping/pong for liveness.

## Verify against the real gateway

Build the gateway and a smoke MCP client from this repo:

```bash
go build -o /tmp/gw ./cmd/salmon-gateway
go build -o /tmp/smoke ./cmd/salmon-smoke

# allowlist your worker's public key, start the gateway:
echo '{"wrk_1":"<your-worker-pubkey-b64>"}' > /tmp/allow.json
SALMON_ADDR=:8080 SALMON_ALLOWLIST=/tmp/allow.json /tmp/gw &

# start YOUR worker pointing at ws://127.0.0.1:8080/salmon, then:
SALMON_MCP_URL=http://127.0.0.1:8080/mcp /tmp/smoke
```

If `smoke` lists `your-alias__yourtool`, reads `salmon://workers`, and gets a result back, your
client interoperates. Consider adding a cross-language integration test under `tests/integration/`
modeled on `test_ts_worker_e2e.py`.

## Contributing it back

See [CONTRIBUTING.md](../../CONTRIBUTING.md). New language clients are very welcome — include an
example, unit tests, and ideally an integration test against the Go gateway.
