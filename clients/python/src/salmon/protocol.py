"""Salmon Protocol wire models (must match Go pkg/salmonproto)."""
from __future__ import annotations

from typing import Any, Optional

from pydantic import BaseModel, Field

TYPE_CONN_HELLO = "conn.hello"
TYPE_CONN_CHALLENGE = "conn.challenge"
TYPE_CONN_AUTH = "conn.auth"
TYPE_CONN_WELCOME = "conn.welcome"
TYPE_CONN_REJECT = "conn.reject"
TYPE_WORKER_REGISTER = "worker.register"
TYPE_WORKER_WELCOME = "worker.welcome"
TYPE_WORKER_REJECT = "worker.reject"
TYPE_WORKER_UPDATE = "worker.update"
TYPE_WORKER_GOODBYE = "worker.goodbye"
TYPE_TASK_DISPATCH = "task.dispatch"
TYPE_TASK_PROGRESS = "task.progress"
TYPE_TASK_RESULT = "task.result"
TYPE_TASK_ERROR = "task.error"
TYPE_TASK_CANCEL = "task.cancel"
TYPE_SYS_PING = "sys.ping"
TYPE_SYS_PONG = "sys.pong"
TYPE_SYS_ERROR = "sys.error"


class Envelope(BaseModel):
    v: int = 1
    type: str
    id: str
    corr: Optional[str] = None
    ts: int
    payload: dict[str, Any] = Field(default_factory=dict)

    def to_json(self) -> str:
        return self.model_dump_json(exclude_none=True)

    @classmethod
    def from_json(cls, raw: str | bytes) -> "Envelope":
        return cls.model_validate_json(raw)


class Worker(BaseModel):
    id: str
    alias: str
    version: str = "1.0.0"
    tags: list[str] = Field(default_factory=list)
    max_concurrency: int = 1
    cost_hint: float = 1.0


class Tool(BaseModel):
    name: str
    description: str
    inputSchema: dict[str, Any]


class RegisterPayload(BaseModel):
    worker: Worker
    tools: list[Tool]
