import asyncio

from salmon.protocol import Envelope, TYPE_TASK_DISPATCH, TYPE_TASK_RESULT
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


def test_tool_decorator_registers_schema():
    w = Worker(worker_id="wrk_1", alias="sum-1")

    @w.tool(description="Summarize text")
    async def summarize(text: str) -> dict:
        return {"summary": text[:3]}

    tools = w.list_tools()
    assert tools[0].name == "summarize"
    assert tools[0].inputSchema["properties"]["text"]["type"] == "string"


async def test_handle_dispatch_emits_result():
    w = Worker(worker_id="wrk_1", alias="sum-1")

    @w.tool(description="d")
    async def summarize(text: str) -> dict:
        return {"summary": text[:2]}

    ws = FakeWS()
    conn = Connection(ws)
    disp = Envelope(type=TYPE_TASK_DISPATCH, id="d1", ts=1,
                    payload={"task_id": "t1", "tool": "summarize", "input": {"text": "hello"}})
    await w._handle_dispatch(conn, disp)

    results = [Envelope.from_json(s) for s in ws.sent if Envelope.from_json(s).type == TYPE_TASK_RESULT]
    assert results[0].payload["result"]["summary"] == "he"
