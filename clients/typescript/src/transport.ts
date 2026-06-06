// WebSocket transport: wraps a `ws` socket with Salmon envelope (de)serialization.
import { randomUUID } from "node:crypto";
import type WebSocket from "ws";
import type { Envelope } from "./protocol.js";

export class Connection {
  private queue: string[] = [];
  private waiters: Array<(raw: string) => void> = [];

  constructor(private readonly ws: WebSocket) {
    ws.on("message", (data: WebSocket.RawData) => {
      const raw = data.toString();
      const waiter = this.waiters.shift();
      if (waiter) waiter(raw);
      else this.queue.push(raw);
    });
  }

  async send(type: string, payload: Record<string, unknown>, corr?: string): Promise<string> {
    const id = randomUUID();
    const env: Envelope = { v: 1, type, id, corr, ts: Math.floor(Date.now() / 1000), payload };
    this.ws.send(JSON.stringify(env));
    return id;
  }

  recv(): Promise<Envelope> {
    const raw = this.queue.shift();
    if (raw !== undefined) return Promise.resolve(JSON.parse(raw) as Envelope);
    return new Promise((resolve) => this.waiters.push((r) => resolve(JSON.parse(r) as Envelope)));
  }
}
