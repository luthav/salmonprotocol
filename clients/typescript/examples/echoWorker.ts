// Example Salmon worker (TypeScript) exposing echo + summarize tools.
import { KeyPair, Worker, type TaskContext } from "../src/index.js";

function buildWorker(): Worker {
  const seed = process.env.SALMON_WORKER_KEY;
  const w = new Worker({
    workerId: process.env.SALMON_ID ?? "wrk_ts",
    alias: process.env.SALMON_ALIAS ?? "echo-ts",
    tags: (process.env.SALMON_TAGS ?? "ts").split(",").filter(Boolean),
    keypair: seed ? KeyPair.fromSeedB64(seed) : KeyPair.generate(),
    jwtSecretB64: process.env.SALMON_JWT_SECRET,
  });

  w.tool(
    { name: "echo", description: "Echo text back", inputSchema: { type: "object", properties: { text: { type: "string" } }, required: ["text"] } },
    async (args) => ({ echo: args.text }),
  );

  w.tool(
    { name: "summarize", description: "Summarize text", inputSchema: { type: "object", properties: { text: { type: "string" } }, required: ["text"] } },
    async (args, ctx: TaskContext) => {
      await ctx.progress(0.5, { message: "summarizing" });
      return { summary: String(args.text).slice(0, 24) };
    },
  );

  return w;
}

await buildWorker().connectAndRun(process.env.SALMON_URL ?? "ws://127.0.0.1:8080/salmon");
