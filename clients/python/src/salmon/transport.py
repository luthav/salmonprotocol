"""WebSocket transport for Salmon workers."""
from __future__ import annotations

import time
import uuid
from typing import Any, Protocol

from .protocol import Envelope


class WSLike(Protocol):
    async def send(self, data: str) -> None: ...
    async def recv(self) -> str | bytes: ...


class Connection:
    """Wraps a websockets connection with Salmon envelope (de)serialization."""

    def __init__(self, ws: WSLike):
        self._ws = ws

    async def send(self, type: str, payload: dict[str, Any], corr: str | None = None) -> str:
        msg_id = str(uuid.uuid4())
        env = Envelope(type=type, id=msg_id, corr=corr, ts=int(time.time()), payload=payload)
        await self._ws.send(env.to_json())
        return msg_id

    async def recv(self) -> Envelope:
        raw = await self._ws.recv()
        return Envelope.from_json(raw)
