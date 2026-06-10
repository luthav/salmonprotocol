# Salmon Protocol — Python client

The reference Python worker library for the [Salmon Protocol](https://github.com/luthav/salmonprotocol):
write a worker that connects *in* to a Salmon gateway, authenticates, registers its tools, and
serves tasks with streaming progress.

- **Package:** `salmon-protocol` (import as `salmon`) · **Python:** 3.12+
- **Auth:** ed25519 challenge-response (default) or nonce-bound HS256 JWT
- **Docs:** [Client wiki](https://github.com/luthav/salmonprotocol/tree/main/docs/wiki) ·
  [Wire protocol](https://github.com/luthav/salmonprotocol/blob/main/docs/wiki/Wire-Protocol.md)

## Install

```bash
uv add salmon-protocol        # or: pip install salmon-protocol
# from this repo:
cd clients/python && uv sync
```

## Minimal worker

```python
import asyncio
from salmon.worker import Worker, TaskContext

w = Worker(worker_id="wrk_1", alias="echo-1")

@w.tool(description="Echo text back")
async def echo(text: str, ctx: TaskContext) -> dict:
    await ctx.progress(0.5, message="working")   # streamed to the MCP consumer
    return {"echo": text}

asyncio.run(w.connect_and_run("ws://127.0.0.1:8080/salmon"))
```

Tool input schemas are derived from the handler's signature; a parameter annotated `TaskContext`
is injected by the library (progress + cancellation), not exposed to consumers.

## Keys

```python
from salmon.auth import KeyPair

kp = KeyPair.generate()
print(kp.pubkey_b64())   # add to the gateway allowlist under your worker id
print(kp.seed_b64())     # secret — reload with KeyPair.from_seed_b64(...)
```

Pass `keypair=KeyPair.from_seed_b64(seed)` to `Worker(...)`, or use JWT auth with
`jwt_secret_b64=...` against a gateway running `SALMON_AUTH=jwt`.

## Examples & tests

```bash
SALMON_URL=ws://127.0.0.1:8080/salmon uv run python examples/echo_worker.py
uv run pytest -q
```

## License

[MIT](https://github.com/luthav/salmonprotocol/blob/main/LICENSE)
