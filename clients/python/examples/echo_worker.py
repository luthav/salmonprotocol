"""Example Salmon worker exposing a single `echo` tool."""
import asyncio
import os

from salmon.auth import KeyPair
from salmon.worker import TaskContext, Worker


def build_worker() -> Worker:
    seed = os.environ.get("SALMON_WORKER_KEY")
    kp = KeyPair.from_seed_b64(seed) if seed else KeyPair.generate()
    w = Worker(
        worker_id=os.environ.get("SALMON_ID", "wrk_1"),
        alias=os.environ.get("SALMON_ALIAS", "echo-1"),
        keypair=kp,
        jwt_secret_b64=os.environ.get("SALMON_JWT_SECRET"),
    )

    @w.tool(description="Echo text back")
    async def echo(text: str, ctx: TaskContext) -> dict:
        await ctx.progress(0.5, message="echoing")
        return {"echo": text}

    return w


async def main() -> None:
    w = build_worker()
    await w.connect_and_run(os.environ.get("SALMON_URL", "ws://127.0.0.1:8080/salmon"))


if __name__ == "__main__":
    asyncio.run(main())
