// Salmon Protocol wire models (must match Go pkg/salmonproto and Python salmon.protocol).

export const TYPE_CONN_HELLO = "conn.hello";
export const TYPE_CONN_CHALLENGE = "conn.challenge";
export const TYPE_CONN_AUTH = "conn.auth";
export const TYPE_CONN_WELCOME = "conn.welcome";
export const TYPE_CONN_REJECT = "conn.reject";
export const TYPE_WORKER_REGISTER = "worker.register";
export const TYPE_WORKER_WELCOME = "worker.welcome";
export const TYPE_WORKER_REJECT = "worker.reject";
export const TYPE_WORKER_UPDATE = "worker.update";
export const TYPE_WORKER_GOODBYE = "worker.goodbye";
export const TYPE_TASK_DISPATCH = "task.dispatch";
export const TYPE_TASK_PROGRESS = "task.progress";
export const TYPE_TASK_RESULT = "task.result";
export const TYPE_TASK_ERROR = "task.error";
export const TYPE_TASK_CANCEL = "task.cancel";
export const TYPE_SYS_PING = "sys.ping";
export const TYPE_SYS_PONG = "sys.pong";
export const TYPE_SYS_ERROR = "sys.error";

export interface Envelope {
  v: number;
  type: string;
  id: string;
  corr?: string | null;
  ts: number;
  payload: Record<string, unknown>;
}

export interface ToolSpec {
  name: string;
  description: string;
  inputSchema: Record<string, unknown>;
}

export interface WorkerSpec {
  id: string;
  alias: string;
  version: string;
  tags: string[];
  max_concurrency: number;
  cost_hint: number;
}

export interface RegisterPayload {
  worker: WorkerSpec;
  tools: ToolSpec[];
}
