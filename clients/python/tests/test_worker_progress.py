import asyncio

from salmon.protocol import TYPE_TASK_DISPATCH, TYPE_TASK_PROGRESS, TYPE_TASK_RESULT, Envelope
from salmon.transport import Connection
from salmon.worker import TaskContext, Worker


class FakeWS:
    def __init__(self):
        self.sent: list[str] = []
        self._inbox: asyncio.Queue[str] = asyncio.Queue()

    async def send(self, data: str):
        self.sent.append(data)

    async def recv(self) -> str:
        return await self._inbox.get()


def test_ctx_param_excluded_from_schema():
    w = Worker(worker_id="wrk_1", alias="sum-1")

    @w.tool(description="d")
    async def work(text: str, ctx: TaskContext) -> dict:
        return {"ok": text}

    schema = w.list_tools()[0].inputSchema
    assert "ctx" not in schema["properties"]
    assert "ctx" not in schema["required"]
    assert "text" in schema["properties"]


async def test_tool_emits_progress():
    w = Worker(worker_id="wrk_1", alias="sum-1")

    @w.tool(description="d")
    async def work(text: str, ctx: TaskContext) -> dict:
        await ctx.progress(0.5, message="half")
        return {"ok": text}

    ws = FakeWS()
    conn = Connection(ws)
    disp = Envelope(type=TYPE_TASK_DISPATCH, id="d", ts=1,
                    payload={"task_id": "t1", "tool": "work", "input": {"text": "hi"}})
    await w._handle_dispatch(conn, disp)

    sent = [Envelope.from_json(s) for s in ws.sent]
    types = [e.type for e in sent]
    assert TYPE_TASK_PROGRESS in types
    assert TYPE_TASK_RESULT in types
    prog = next(e for e in sent if e.type == TYPE_TASK_PROGRESS)
    assert prog.payload["progress"] == 0.5
    assert prog.payload["message"] == "half"
    assert prog.payload["task_id"] == "t1"
