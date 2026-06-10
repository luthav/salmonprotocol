"""Salmon Worker: declare context (tools) and serve dispatched tasks."""
from __future__ import annotations

import asyncio
import base64
import inspect
import time
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from typing import Any

import jwt as pyjwt
import websockets

from .auth import KeyPair
from .protocol import (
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
    RegisterPayload,
    Tool,
)
from .protocol import (
    Worker as WorkerSpec,
)
from .transport import Connection

_PY_TO_JSON = {str: "string", int: "integer", float: "number", bool: "boolean"}


class WorkerError(Exception):
    pass


class TaskContext:
    """Passed to a tool (via a parameter annotated `TaskContext`) so it can stream
    progress back to the gateway during execution."""

    def __init__(self, conn: Connection, task_id: str):
        self._conn = conn
        self._task_id = task_id

    async def progress(self, progress: float, total: float | None = None,
                       message: str | None = None) -> None:
        payload: dict[str, Any] = {"task_id": self._task_id, "progress": progress}
        if total is not None:
            payload["total"] = total
        if message is not None:
            payload["message"] = message
        await self._conn.send(TYPE_TASK_PROGRESS, payload)


@dataclass
class _Registered:
    fn: Callable[..., Awaitable[Any]]
    tool: Tool
    ctx_param: str | None = None


def _ctx_param_name(fn) -> str | None:
    """Return the name of the tool parameter annotated `TaskContext`, if any."""
    for name, p in inspect.signature(fn).parameters.items():
        if p.annotation is TaskContext:
            return name
    return None


class Worker:
    def __init__(self, worker_id: str, alias: str, version: str = "1.0.0",
                 tags: list[str] | None = None, max_concurrency: int = 1,
                 cost_hint: float = 1.0, keypair: KeyPair | None = None,
                 jwt_secret_b64: str | None = None):
        self.spec = WorkerSpec(id=worker_id, alias=alias, version=version,
                               tags=tags or [], max_concurrency=max_concurrency,
                               cost_hint=cost_hint)
        self.keypair = keypair or KeyPair.generate()
        self._jwt_secret = base64.b64decode(jwt_secret_b64) if jwt_secret_b64 else None
        self._tools: dict[str, _Registered] = {}

    def _credential(self, nonce_b64: str) -> str:
        """Produce the conn.auth credential for the challenge: a nonce-bound HS256
        JWT when a shared secret is configured, otherwise an ed25519 signature."""
        if self._jwt_secret is not None:
            return pyjwt.encode(
                {"sub": self.spec.id, "nonce": nonce_b64, "exp": int(time.time()) + 60},
                self._jwt_secret, algorithm="HS256",
            )
        return self.keypair.sign(nonce_b64)

    def tool(self, description: str = ""):
        def deco(fn: Callable[..., Awaitable[Any]]):
            ctx_param = _ctx_param_name(fn)
            schema = self._schema_from_signature(fn, skip=ctx_param)
            self._tools[fn.__name__] = _Registered(
                fn=fn, tool=Tool(name=fn.__name__, description=description, inputSchema=schema),
                ctx_param=ctx_param)
            return fn
        return deco

    def _schema_from_signature(self, fn, skip: str | None = None) -> dict[str, Any]:
        props: dict[str, Any] = {}
        required: list[str] = []
        for name, p in inspect.signature(fn).parameters.items():
            if name == skip:
                continue
            json_type = _PY_TO_JSON.get(p.annotation, "string")
            props[name] = {"type": json_type}
            if p.default is inspect.Parameter.empty:
                required.append(name)
        return {"type": "object", "properties": props, "required": required}

    def list_tools(self) -> list[Tool]:
        return [r.tool for r in self._tools.values()]

    def register_payload(self) -> RegisterPayload:
        return RegisterPayload(worker=self.spec, tools=self.list_tools())

    async def _handle_dispatch(self, conn: Connection, env) -> None:
        task_id = env.payload["task_id"]
        tool_name = env.payload["tool"]
        args = env.payload.get("input", {})
        reg = self._tools.get(tool_name)
        if reg is None:
            await conn.send(TYPE_TASK_ERROR, {"task_id": task_id, "code": "TOOL_ERROR",
                                              "message": f"unknown tool {tool_name}"})
            return
        kwargs = dict(args)
        if reg.ctx_param:
            kwargs[reg.ctx_param] = TaskContext(conn, task_id)
        try:
            result = await reg.fn(**kwargs)
            await conn.send(TYPE_TASK_RESULT, {"task_id": task_id, "result": result})
        except TypeError as e:
            await conn.send(
                TYPE_TASK_ERROR, {"task_id": task_id, "code": "BAD_INPUT", "message": str(e)}
            )
        except Exception as e:  # noqa: BLE001
            await conn.send(
                TYPE_TASK_ERROR, {"task_id": task_id, "code": "TOOL_ERROR", "message": str(e)}
            )

    async def connect_and_run(self, url: str) -> None:
        async with websockets.connect(url, subprotocols=["salmon.v1"]) as ws:
            await self._run_with_ws(ws)

    async def _run_with_ws(self, ws) -> None:
        conn = Connection(ws)
        # CONNECTING / AUTHENTICATING
        await conn.send(TYPE_CONN_HELLO, {
            "worker_id": self.spec.id, "alias": self.spec.alias,
            "pubkey": self.keypair.pubkey_b64(), "proto_versions": [1],
        })
        ch = await conn.recv()
        if ch.type == TYPE_CONN_REJECT:
            raise WorkerError(f"rejected: {ch.payload}")
        if ch.type != TYPE_CONN_CHALLENGE:
            raise WorkerError(f"expected challenge, got {ch.type}")
        await conn.send(TYPE_CONN_AUTH, {"signature": self._credential(ch.payload["nonce"])})
        welcome = await conn.recv()
        if welcome.type != TYPE_CONN_WELCOME:
            raise WorkerError(f"auth failed: {welcome.payload}")
        # ADMISSION
        await conn.send(TYPE_WORKER_REGISTER, self.register_payload().model_dump())
        admit = await conn.recv()
        if admit.type != TYPE_WORKER_WELCOME:
            raise WorkerError(f"admission failed: {admit.payload}")
        # ACTIVE
        await self._serve(conn)

    async def _serve(self, conn: Connection) -> None:
        running: dict[str, asyncio.Task] = {}
        try:
            while True:
                env = await conn.recv()
                if env.type == TYPE_TASK_DISPATCH:
                    tid = env.payload["task_id"]
                    task = asyncio.create_task(self._handle_dispatch(conn, env))
                    running[tid] = task
                    task.add_done_callback(lambda t, k=tid: running.pop(k, None))
                elif env.type == TYPE_TASK_CANCEL:
                    tid = env.payload.get("task_id")
                    task = running.get(tid)
                    if task is not None:
                        task.cancel()
                        await conn.send(TYPE_TASK_ERROR, {"task_id": tid, "code": "CANCELLED",
                                                          "message": "task cancelled"})
                elif env.type == TYPE_SYS_PING:
                    await conn.send(TYPE_SYS_PONG, {})
        finally:
            for task in running.values():
                task.cancel()
