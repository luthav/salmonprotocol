import json
import os
import socket
import subprocess
import time
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
GO_BIN = os.path.expanduser("~/.local/go/bin/go")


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


@pytest.fixture
def salmon_stack(tmp_path):
    go = GO_BIN if os.path.exists(GO_BIN) else "go"

    # 1. Generate a fixed keypair (seed) so allowlist pubkey == worker key.
    gen = subprocess.run(
        ["uv", "run", "python", "-c",
         "from salmon.auth import KeyPair; kp=KeyPair.generate(); "
         "print(kp.seed_b64()); print(kp.pubkey_b64())"],
        cwd=ROOT / "clients/python", capture_output=True, text=True, check=True)
    seed_b64, pubkey_b64 = gen.stdout.strip().splitlines()

    # 2. Build gateway binary.
    subprocess.run([go, "build", "-o", str(tmp_path / "gw"), "./cmd/salmon-gateway"],
                   cwd=ROOT, check=True)

    # 3. Write allowlist.
    allow = tmp_path / "workers.allowlist.json"
    allow.write_text(json.dumps({"wrk_1": pubkey_b64}))

    # 4. Start gateway.
    port = _free_port()
    gw_env = {**os.environ, "SALMON_ADDR": f":{port}", "SALMON_DEBUG": "1",
              "SALMON_ALLOWLIST": str(allow)}
    gw_proc = subprocess.Popen([str(tmp_path / "gw")], cwd=ROOT, env=gw_env)
    _wait_port(port)

    yield {"port": port, "root": ROOT, "seed_b64": seed_b64}

    gw_proc.terminate()
    gw_proc.wait(timeout=5)
