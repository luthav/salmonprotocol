import asyncio

from salmon.protocol import Envelope, TYPE_SYS_PING, TYPE_SYS_PONG
from salmon.transport import Connection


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


async def test_send_serializes_envelope():
    ws = FakeWS()
    conn = Connection(ws)
    await conn.send(TYPE_SYS_PING, {})
    assert len(ws.sent) == 1
    env = Envelope.from_json(ws.sent[0])
    assert env.type == TYPE_SYS_PING


async def test_recv_parses_envelope():
    ws = FakeWS()
    conn = Connection(ws)
    ws.feed(Envelope(type=TYPE_SYS_PONG, id="x", ts=1).to_json())
    env = await conn.recv()
    assert env.type == TYPE_SYS_PONG
