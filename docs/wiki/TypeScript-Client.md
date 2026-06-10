# TypeScript Client

The reference Salmon worker library for Node 20+. Source: [`clients/typescript`](../../clients/typescript).

## Install

```bash
cd clients/typescript
npm install
```

The package is `@salmonprotocol/client`. From your own project, depend on the path or publish it to your
registry. It ships ESM with type declarations.

## Minimal worker

```ts
import { Worker } from "@salmonprotocol/client";

const w = new Worker({ workerId: "wrk_1", alias: "echo-1" });

w.tool(
  { name: "echo", description: "Echo text back",
    inputSchema: { type: "object", properties: { text: { type: "string" } }, required: ["text"] } },
  async (args) => ({ echo: args.text }),
);

await w.connectAndRun("ws://127.0.0.1:8080/salmon");
```

Unlike the Python client, you pass the tool's `inputSchema` explicitly (TypeScript types are erased
at runtime). Provide a JSON-Schema object; use `{ type: "object" }` for "any input".

## Streaming progress

The handler's second argument is a `TaskContext`:

```ts
w.tool(
  { name: "summarize", description: "Summarize a document",
    inputSchema: { type: "object", properties: { text: { type: "string" } }, required: ["text"] } },
  async (args, ctx) => {
    await ctx.progress(0.25, { message: "reading" });
    // … work …
    await ctx.progress(0.75, { total: 1, message: "writing" });
    return { summary: String(args.text).slice(0, 200) };
  },
);
```

## Cancellation

`ctx.signal` is an `AbortSignal` that fires when the gateway cancels the task. Pass it to
cancellable APIs (e.g. `fetch`), or check `ctx.signal.aborted`:

```ts
w.tool({ name: "fetchPage", inputSchema: { type: "object", properties: { url: { type: "string" } } } },
  async (args, ctx) => {
    const res = await fetch(String(args.url), { signal: ctx.signal });
    return { status: res.status };
  });
```

## Worker options

```ts
new Worker({
  workerId: "wrk_1",
  alias: "nlp-1",
  version: "1.2.0",
  tags: ["nlp", "gpu"],
  maxConcurrency: 4,
  costHint: 1.5,
  keypair: KeyPair.generate(),     // or KeyPair.fromSeedB64(seed)
  jwtSecretB64: undefined,         // set to use the JWT auth provider
});
```

## Keys

```ts
import { KeyPair } from "@salmonprotocol/client";

const kp = KeyPair.generate();
console.log(kp.pubkeyB64());  // add to the gateway allowlist under the worker id
console.log(kp.seedB64());    // secret; reload with KeyPair.fromSeedB64(...)
```

In examples/containers the seed is read from `SALMON_WORKER_KEY`.

## JWT auth

```ts
const w = new Worker({ workerId: "wrk_1", alias: "echo-1",
                       jwtSecretB64: process.env.SALMON_JWT_SECRET });
```

Run the gateway with `SALMON_AUTH=jwt` and a matching `SALMON_JWT_SECRETS` file.

## Errors

Throwing inside a handler produces a `task.error` with code `TOOL_ERROR` and the error message.
A cancelled task reports `CANCELLED`.

## Running the example

```bash
cd clients/typescript
SALMON_URL=ws://127.0.0.1:8080/salmon npx tsx examples/echoWorker.ts
```

## Testing & build

```bash
cd clients/typescript
npx tsc --noEmit   # typecheck
npx vitest run     # unit tests
npm run build      # emit dist/
```
