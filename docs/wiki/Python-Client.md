# Python Client

The reference Salmon worker library for Python 3.12+. Source: [`clients/python`](../../clients/python).

## Install

The package lives in this repo (src layout, managed with [uv](https://docs.astral.sh/uv/)):

```bash
cd clients/python
uv sync
```

To use it from your own project, depend on the path (or publish it to your index):

```toml
# pyproject.toml
[project]
dependencies = ["salmon @ file:///path/to/clients/python"]
```

## Minimal worker

```python
import asyncio
from salmon.worker import Worker, TaskContext

w = Worker(worker_id="wrk_1", alias="echo-1")

@w.tool(description="Echo text back")
async def echo(text: str) -> dict:
    return {"echo": text}

asyncio.run(w.connect_and_run("ws://127.0.0.1:8080/salmon"))
```

The `@w.tool` decorator infers the JSON-Schema input from the function signature and type hints.
Parameter names become schema properties; parameters without a default are `required`.

## Streaming progress

Add a parameter annotated `TaskContext` — it is injected at call time and excluded from the tool's
input schema:

```python
@w.tool(description="Summarize a document")
async def summarize(text: str, ctx: TaskContext) -> dict:
    await ctx.progress(0.25, message="reading")
    # … work …
    await ctx.progress(0.75, total=1.0, message="writing")
    return {"summary": text[:200]}
```

Each `ctx.progress(...)` is relayed to the consumer as an MCP progress notification (when the
consumer supplied a progress token).

## Cancellation

When the gateway sends `task.cancel`, the library cancels the asyncio task running your handler;
your `await` points raise `asyncio.CancelledError`. Clean up with `try/finally` if needed:

```python
@w.tool()
async def long_job(n: int, ctx: TaskContext) -> dict:
    try:
        for i in range(n):
            await asyncio.sleep(1)
            await ctx.progress(i / n)
        return {"done": True}
    finally:
        release_resources()
```

## Worker options

```python
Worker(
    worker_id="wrk_1",
    alias="nlp-1",
    version="1.2.0",
    tags=["nlp", "gpu"],
    max_concurrency=4,
    cost_hint=1.5,
    keypair=KeyPair.generate(),     # or KeyPair.from_seed_b64(seed)
    jwt_secret_b64=None,            # set to use the JWT auth provider
)
```

## Keys

```python
from salmon.auth import KeyPair

kp = KeyPair.generate()
print(kp.pubkey_b64())   # add this to the gateway allowlist under the worker id
print(kp.seed_b64())     # keep this secret; load later with KeyPair.from_seed_b64(...)
```

Pass the keypair into `Worker(..., keypair=kp)`. In examples/containers the seed is read from the
`SALMON_WORKER_KEY` environment variable.

## JWT auth

```python
w = Worker(worker_id="wrk_1", alias="echo-1",
           jwt_secret_b64=os.environ["SALMON_JWT_SECRET"])
```

Run the gateway with `SALMON_AUTH=jwt` and a matching `SALMON_JWT_SECRETS` file.

## Errors

Raising inside a handler maps to a `task.error`:

- `TypeError` (e.g. wrong/missing arguments) → `BAD_INPUT`
- any other exception → `TOOL_ERROR` (the message is forwarded)
- cancellation → `CANCELLED`

## Running the example

```bash
cd clients/python
SALMON_URL=ws://127.0.0.1:8080/salmon uv run python examples/echo_worker.py
```

## Testing

```bash
cd clients/python
uv run pytest -q
```
