# Salmon Protocol — TypeScript client

The reference TypeScript/Node worker library for the
[Salmon Protocol](https://github.com/luthav/salmonprotocol): write a worker that connects *in* to
a Salmon gateway, authenticates, registers its tools, and serves tasks with streaming progress.

- **Package:** `@salmonprotocol/client` (ESM + type declarations) · **Node:** 20+
- **Auth:** ed25519 challenge-response (default) or nonce-bound HS256 JWT
- **Docs:** [Client wiki](https://github.com/luthav/salmonprotocol/tree/main/docs/wiki) ·
  [Wire protocol](https://github.com/luthav/salmonprotocol/blob/main/docs/wiki/Wire-Protocol.md)

## Install

```bash
npm install @salmonprotocol/client
# from this repo:
cd clients/typescript && npm install
```

## Minimal worker

```ts
import { Worker } from "@salmonprotocol/client";

const w = new Worker({ workerId: "wrk_1", alias: "echo-1" });

w.tool(
  { name: "echo", description: "Echo text back",
    inputSchema: { type: "object", properties: { text: { type: "string" } }, required: ["text"] } },
  async (args, ctx) => {
    await ctx.progress(0.5, { message: "working" });   // streamed to the MCP consumer
    return { echo: args.text };
  },
);

await w.connectAndRun("ws://127.0.0.1:8080/salmon");
```

You pass each tool's JSON-Schema `inputSchema` explicitly (TypeScript types are erased at runtime).
`ctx.signal` is an `AbortSignal` that fires if the gateway cancels the task.

## Keys

```ts
import { KeyPair } from "@salmonprotocol/client";

const kp = KeyPair.generate();
console.log(kp.pubkeyB64());  // add to the gateway allowlist under your worker id
console.log(kp.seedB64());    // secret — reload with KeyPair.fromSeedB64(...)
```

Pass `keypair` to `new Worker({...})`, or use JWT auth with `jwtSecretB64` against a gateway
running `SALMON_AUTH=jwt`.

## Examples & tests

```bash
SALMON_URL=ws://127.0.0.1:8080/salmon npx tsx examples/echoWorker.ts
npx tsc --noEmit && npx vitest run
```

## License

[MIT](https://github.com/luthav/salmonprotocol/blob/main/LICENSE)
