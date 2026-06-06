import asyncio
import base64

import pytest
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

from salmon.protocol import (
    Envelope,
    TYPE_CONN_AUTH,
    TYPE_CONN_CHALLENGE,
    TYPE_CONN_HELLO,
    TYPE_CONN_WELCOME,
    TYPE_WORKER_REGISTER,
    TYPE_WORKER_WELCOME,
)
from salmon.protocol import TYPE_CONN_REJECT, TYPE_WORKER_REJECT
from salmon.worker import Worker, WorkerError


class _StopLoop(Exception):
    pass


class ScriptWS:
    """Plays the gateway side of the handshake against the worker."""

    def __init__(self):
        self.sent: list[str] = []
        self._inbox: asyncio.Queue[str] = asyncio.Queue()
        self.nonce = b"0123456789abcdef0123456789abcdef"

    async def send(self, data: str):
        self.sent.append(data)
        env = Envelope.from_json(data)
        if env.type == TYPE_CONN_HELLO:
            await self._reply(TYPE_CONN_CHALLENGE,
                              {"nonce": base64.b64encode(self.nonce).decode(), "server_versions": [1]})
        elif env.type == TYPE_CONN_AUTH:
            await self._reply(TYPE_CONN_WELCOME, {"session_id": "s1", "heartbeat_interval_s": 20})
        elif env.type == TYPE_WORKER_REGISTER:
            await self._reply(TYPE_WORKER_WELCOME, {})
            raise _StopLoop()

    async def _reply(self, type: str, payload: dict):
        self._inbox.put_nowait(Envelope(type=type, id="g", ts=1, payload=payload).to_json())

    async def recv(self) -> str:
        return await self._inbox.get()


class RejectWS:
    """Gateway side that rejects the worker right after hello."""
    def __init__(self):
        self._inbox: asyncio.Queue[str] = asyncio.Queue()

    async def send(self, data: str):
        env = Envelope.from_json(data)
        if env.type == TYPE_CONN_HELLO:
            self._inbox.put_nowait(Envelope(type=TYPE_CONN_REJECT, id="g", ts=1,
                                            payload={"code": "AUTH_FAILED", "reason": "no"}).to_json())

    async def recv(self) -> str:
        return await self._inbox.get()


async def test_run_raises_on_reject():
    w = Worker(worker_id="wrk_1", alias="sum-1")
    with pytest.raises(WorkerError):
        await w._run_with_ws(RejectWS())


async def test_connect_runs_handshake_and_registers():
    w = Worker(worker_id="wrk_1", alias="sum-1")

    @w.tool(description="d")
    async def summarize(text: str) -> dict:
        return {"summary": text}

    ws = ScriptWS()
    with pytest.raises(_StopLoop):
        await w._run_with_ws(ws)

    sent_types = [Envelope.from_json(s).type for s in ws.sent]
    assert sent_types[0] == TYPE_CONN_HELLO
    assert TYPE_CONN_AUTH in sent_types
    assert TYPE_WORKER_REGISTER in sent_types
    auth_env = next(Envelope.from_json(s) for s in ws.sent if Envelope.from_json(s).type == TYPE_CONN_AUTH)
    pub = Ed25519PublicKey.from_public_bytes(base64.b64decode(w.keypair.pubkey_b64()))
    pub.verify(base64.b64decode(auth_env.payload["signature"]), ws.nonce)
