import json
import os
import subprocess
import time
import urllib.request

import pytest


@pytest.mark.integration
def test_dispatch_through_gateway_to_python_worker(salmon_stack):
    s = salmon_stack
    worker = subprocess.Popen(
        ["uv", "run", "python", "examples/echo_worker.py"],
        cwd=s["root"] / "clients/python",
        env={**os.environ, "SALMON_WORKER_KEY": s["seed_b64"],
             "SALMON_URL": f"ws://127.0.0.1:{s['port']}/salmon"},
    )
    try:
        time.sleep(1.5)  # allow admission
        req = urllib.request.Request(
            f"http://127.0.0.1:{s['port']}/debug/dispatch",
            data=json.dumps({"alias": "echo-1", "tool": "echo",
                             "input": {"text": "hello salmon"}}).encode(),
            headers={"Content-Type": "application/json"},
        )
        with urllib.request.urlopen(req, timeout=5) as resp:
            body = json.loads(resp.read())
        assert body["echo"] == "hello salmon"
    finally:
        worker.terminate()
        worker.wait(timeout=5)
