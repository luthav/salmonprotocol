"""Demo worker for the monitor screenshot: identity + tags + tools from env."""
import asyncio
import os

from salmon.auth import KeyPair
from salmon.worker import TaskContext, Worker


def build() -> Worker:
    kp = KeyPair.from_seed_b64(os.environ["SALMON_WORKER_KEY"])
    tags = [t for t in os.environ.get("SALMON_TAGS", "").split(",") if t]
    w = Worker(
        worker_id=os.environ["SALMON_ID"],
        alias=os.environ["SALMON_ALIAS"],
        version=os.environ.get("SALMON_VERSION", "1.0.0"),
        tags=tags,
        max_concurrency=int(os.environ.get("SALMON_MAXC", "2")),
        cost_hint=float(os.environ.get("SALMON_COST", "1.0")),
        keypair=kp,
    )

    @w.tool(description="Echo text back")
    async def echo(text: str) -> dict:
        return {"echo": text}

    @w.tool(description="Summarize text")
    async def summarize(text: str, ctx: TaskContext) -> dict:
        await ctx.progress(0.5, message="summarizing")
        return {"summary": text[:24]}

    return w


async def main() -> None:
    await build().connect_and_run(os.environ.get("SALMON_URL", "ws://127.0.0.1:8255/salmon"))


if __name__ == "__main__":
    asyncio.run(main())
