// Salmon Worker: declare context (tools) and serve dispatched tasks. Mirrors salmon.worker.
import WebSocket from "ws";
import { KeyPair, makeJwt } from "./auth.js";
import { Connection } from "./transport.js";
import {
  TYPE_CONN_AUTH,
  TYPE_CONN_CHALLENGE,
  TYPE_CONN_HELLO,
  TYPE_CONN_REJECT,
  TYPE_CONN_WELCOME,
  TYPE_SYS_PING,
  TYPE_SYS_PONG,
  TYPE_TASK_CANCEL,
  TYPE_TASK_DISPATCH,
  TYPE_TASK_ERROR,
  TYPE_TASK_PROGRESS,
  TYPE_TASK_RESULT,
  TYPE_WORKER_REGISTER,
  TYPE_WORKER_WELCOME,
  type RegisterPayload,
  type ToolSpec,
  type WorkerSpec,
} from "./protocol.js";

export class WorkerError extends Error {}

export interface TaskContext {
  signal: AbortSignal;
  progress(progress: number, opts?: { total?: number; message?: string }): Promise<void>;
}

export type ToolHandler = (args: Record<string, unknown>, ctx: TaskContext) => Promise<unknown>;

interface Registered {
  spec: ToolSpec;
  handler: ToolHandler;
}

export interface WorkerOptions {
  workerId: string;
  alias: string;
  version?: string;
  tags?: string[];
  maxConcurrency?: number;
  costHint?: number;
  keypair?: KeyPair;
  jwtSecretB64?: string;
}

export class Worker {
  readonly spec: WorkerSpec;
  readonly keypair: KeyPair;
  private readonly jwtSecret?: Buffer;
  private readonly tools = new Map<string, Registered>();

  constructor(opts: WorkerOptions) {
    this.spec = {
      id: opts.workerId,
      alias: opts.alias,
      version: opts.version ?? "1.0.0",
      tags: opts.tags ?? [],
      max_concurrency: opts.maxConcurrency ?? 1,
      cost_hint: opts.costHint ?? 1.0,
    };
    this.keypair = opts.keypair ?? KeyPair.generate();
    this.jwtSecret = opts.jwtSecretB64 ? Buffer.from(opts.jwtSecretB64, "base64") : undefined;
  }

  tool(
    def: { name: string; description?: string; inputSchema?: Record<string, unknown> },
    handler: ToolHandler,
  ): void {
    this.tools.set(def.name, {
      spec: {
        name: def.name,
        description: def.description ?? "",
        inputSchema: def.inputSchema ?? { type: "object" },
      },
      handler,
    });
  }

  listTools(): ToolSpec[] {
    return [...this.tools.values()].map((r) => r.spec);
  }

  registerPayload(): RegisterPayload {
    return { worker: this.spec, tools: this.listTools() };
  }

  private credential(nonceB64: string): string {
    if (this.jwtSecret) return makeJwt(this.spec.id, nonceB64, this.jwtSecret);
    return this.keypair.sign(nonceB64);
  }

  async connectAndRun(url: string): Promise<void> {
    const ws = new WebSocket(url, "salmon.v1");
    await new Promise<void>((resolve, reject) => {
      ws.once("open", () => resolve());
      ws.once("error", reject);
    });
    await this.runWithWs(ws);
  }

  async runWithWs(ws: WebSocket): Promise<void> {
    const conn = new Connection(ws);
    await conn.send(TYPE_CONN_HELLO, {
      worker_id: this.spec.id,
      alias: this.spec.alias,
      pubkey: this.keypair.pubkeyB64(),
      proto_versions: [1],
    });
    const ch = await conn.recv();
    if (ch.type === TYPE_CONN_REJECT) throw new WorkerError(`rejected: ${JSON.stringify(ch.payload)}`);
    if (ch.type !== TYPE_CONN_CHALLENGE) throw new WorkerError(`expected challenge, got ${ch.type}`);
    await conn.send(TYPE_CONN_AUTH, { signature: this.credential(ch.payload.nonce as string) });

    const welcome = await conn.recv();
    if (welcome.type !== TYPE_CONN_WELCOME) throw new WorkerError(`auth failed: ${JSON.stringify(welcome.payload)}`);

    await conn.send(TYPE_WORKER_REGISTER, this.registerPayload() as unknown as Record<string, unknown>);
    const admit = await conn.recv();
    if (admit.type !== TYPE_WORKER_WELCOME) throw new WorkerError(`admission failed: ${JSON.stringify(admit.payload)}`);

    await this.serve(conn);
  }

  private async serve(conn: Connection): Promise<void> {
    const running = new Map<string, AbortController>();
    for (;;) {
      const env = await conn.recv();
      if (env.type === TYPE_TASK_DISPATCH) {
        const p = env.payload as { task_id: string; tool: string; input?: Record<string, unknown> };
        const ac = new AbortController();
        running.set(p.task_id, ac);
        void this.handleDispatch(conn, p, ac.signal).finally(() => running.delete(p.task_id));
      } else if (env.type === TYPE_TASK_CANCEL) {
        const tid = env.payload.task_id as string;
        const ac = running.get(tid);
        if (ac) {
          ac.abort();
          await conn.send(TYPE_TASK_ERROR, { task_id: tid, code: "CANCELLED", message: "task cancelled" });
        }
      } else if (env.type === TYPE_SYS_PING) {
        await conn.send(TYPE_SYS_PONG, {});
      }
    }
  }

  private async handleDispatch(
    conn: Connection,
    p: { task_id: string; tool: string; input?: Record<string, unknown> },
    signal: AbortSignal,
  ): Promise<void> {
    const reg = this.tools.get(p.tool);
    if (!reg) {
      await conn.send(TYPE_TASK_ERROR, { task_id: p.task_id, code: "TOOL_ERROR", message: `unknown tool ${p.tool}` });
      return;
    }
    const ctx: TaskContext = {
      signal,
      progress: async (progress, opts) => {
        const payload: Record<string, unknown> = { task_id: p.task_id, progress };
        if (opts?.total != null) payload.total = opts.total;
        if (opts?.message != null) payload.message = opts.message;
        await conn.send(TYPE_TASK_PROGRESS, payload);
      },
    };
    try {
      const result = await reg.handler(p.input ?? {}, ctx);
      await conn.send(TYPE_TASK_RESULT, { task_id: p.task_id, result });
    } catch (e) {
      if (signal.aborted) return; // cancellation already reported by the serve loop
      await conn.send(TYPE_TASK_ERROR, {
        task_id: p.task_id,
        code: "TOOL_ERROR",
        message: e instanceof Error ? e.message : String(e),
      });
    }
  }
}
