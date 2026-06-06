import asyncio
import base64

import jwt as pyjwt

from salmon.protocol import (
    Envelope,
    TYPE_SYS_PING,
    TYPE_SYS_PONG,
    TYPE_TASK_CANCEL,
    TYPE_TASK_DISPATCH,
    TYPE_TASK_ERROR,
)
from salmon.transport import Connection
from salmon.worker import Worker


class FakeWS:
    def __init__(self):
        self.sent: list[str] = []
        self._inbox: asyncio.Queue[str] = asyncio.Queue()

    async def send(self, data: str):
        self.sent.append(data)

    async def recv(self) -> str:
        return await self._inbox.get()

    def feed(self, raw: str):
        self._inbox.put_nowait(raw)


def _dispatch(tool: str, inp: dict) -> Envelope:
    return Envelope(type=TYPE_TASK_DISPATCH, id="d", ts=1,
                    payload={"task_id": "t1", "tool": tool, "input": inp})


async def test_unknown_tool_errors():
    w = Worker(worker_id="w", alias="a")
    ws = FakeWS()
    await w._handle_dispatch(Connection(ws), _dispatch("nope", {}))
    err = Envelope.from_json(ws.sent[0])
    assert err.type == TYPE_TASK_ERROR and err.payload["code"] == "TOOL_ERROR"


async def test_bad_input_errors():
    w = Worker(worker_id="w", alias="a")

    @w.tool()
    async def need(text: str) -> dict:
        return {"text": text}

    ws = FakeWS()
    await w._handle_dispatch(Connection(ws), _dispatch("need", {}))  # missing 'text'
    err = Envelope.from_json(ws.sent[0])
    assert err.type == TYPE_TASK_ERROR and err.payload["code"] == "BAD_INPUT"


async def test_tool_exception_errors():
    w = Worker(worker_id="w", alias="a")

    @w.tool()
    async def boom(text: str) -> dict:
        raise RuntimeError("kaboom")

    ws = FakeWS()
    await w._handle_dispatch(Connection(ws), _dispatch("boom", {"text": "x"}))
    err = Envelope.from_json(ws.sent[0])
    assert err.type == TYPE_TASK_ERROR and err.payload["code"] == "TOOL_ERROR"
    assert "kaboom" in err.payload["message"]


async def test_serve_answers_ping():
    w = Worker(worker_id="w", alias="a")
    ws = FakeWS()
    conn = Connection(ws)
    ws.feed(Envelope(type=TYPE_SYS_PING, id="p", ts=1).to_json())

    task = asyncio.create_task(w._serve(conn))
    await asyncio.sleep(0.05)
    task.cancel()
    assert any(Envelope.from_json(s).type == TYPE_SYS_PONG for s in ws.sent)


async def test_serve_cancels_running_task():
    w = Worker(worker_id="w", alias="a")
    started = asyncio.Event()

    @w.tool()
    async def slow(text: str) -> dict:
        started.set()
        await asyncio.sleep(10)
        return {"x": text}

    ws = FakeWS()
    conn = Connection(ws)
    ws.feed(Envelope(type=TYPE_TASK_DISPATCH, id="d", ts=1,
                     payload={"task_id": "t1", "tool": "slow", "input": {"text": "hi"}}).to_json())
    serve = asyncio.create_task(w._serve(conn))
    await asyncio.wait_for(started.wait(), 1)  # tool is running
    ws.feed(Envelope(type=TYPE_TASK_CANCEL, id="c", ts=1, payload={"task_id": "t1"}).to_json())
    await asyncio.sleep(0.1)
    serve.cancel()

    errs = [Envelope.from_json(s) for s in ws.sent if Envelope.from_json(s).type == TYPE_TASK_ERROR]
    assert errs and errs[0].payload["code"] == "CANCELLED"


def test_jwt_credential_is_nonce_bound():
    secret = b"shared-secret-value"
    w = Worker(worker_id="wrk_1", alias="a", jwt_secret_b64=base64.b64encode(secret).decode())
    nonce_b64 = base64.b64encode(b"the-challenge-nonce").decode()
    token = w._credential(nonce_b64)
    claims = pyjwt.decode(token, secret, algorithms=["HS256"])
    assert claims["sub"] == "wrk_1"
    assert claims["nonce"] == nonce_b64
