import json
import os
import shutil
import socket
import subprocess
import time
import urllib.request
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
GO_BIN = os.path.expanduser("~/.local/go/bin/go")
TS = ROOT / "clients/typescript"


def _free_port() -> int:
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    p = s.getsockname()[1]
    s.close()
    return p


def _wait_port(port: int, timeout: float = 5.0):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with socket.create_connection(("127.0.0.1", port), 0.2):
                return
        except OSError:
            time.sleep(0.05)
    raise RuntimeError("gateway did not start")


@pytest.mark.integration
@pytest.mark.skipif(shutil.which("npx") is None, reason="node/npx not available")
def test_ts_worker_through_gateway(tmp_path):
    go = GO_BIN if os.path.exists(GO_BIN) else "go"
    if not (TS / "node_modules").exists():
        subprocess.run(["npm", "install"], cwd=TS, check=True)

    gen = subprocess.run(["npx", "tsx", "examples/genkey.ts"], cwd=TS,
                         capture_output=True, text=True, check=True)
    seed, pubkey = gen.stdout.strip().split()

    subprocess.run([go, "build", "-o", str(tmp_path / "gw"), "./cmd/salmon-gateway"],
                   cwd=ROOT, check=True)
    (tmp_path / "allow.json").write_text(json.dumps({"wrk_ts": pubkey}))

    port = _free_port()
    gw = subprocess.Popen([str(tmp_path / "gw")], cwd=ROOT, env={
        **os.environ, "SALMON_ADDR": f":{port}", "SALMON_DEBUG": "1",
        "SALMON_ALLOWLIST": str(tmp_path / "allow.json")})
    _wait_port(port)

    worker = subprocess.Popen(["npx", "tsx", "examples/echoWorker.ts"], cwd=TS, env={
        **os.environ, "SALMON_ID": "wrk_ts", "SALMON_ALIAS": "echo-ts",
        "SALMON_WORKER_KEY": seed, "SALMON_URL": f"ws://127.0.0.1:{port}/salmon"})
    try:
        time.sleep(3)  # allow TS worker startup + admission
        req = urllib.request.Request(
            f"http://127.0.0.1:{port}/debug/dispatch",
            data=json.dumps({"alias": "echo-ts", "tool": "echo", "input": {"text": "hi ts"}}).encode(),
            headers={"Content-Type": "application/json"},
        )
        with urllib.request.urlopen(req, timeout=5) as resp:
            body = json.loads(resp.read())
        assert body["echo"] == "hi ts"
    finally:
        worker.terminate()
        gw.terminate()
        worker.wait(timeout=5)
        gw.wait(timeout=5)
