import json

from salmon.protocol import Envelope, RegisterPayload, Tool, Worker, TYPE_TASK_DISPATCH


def test_envelope_round_trip():
    e = Envelope(v=1, type="sys.ping", id="id-1", ts=1730000000, payload={})
    raw = e.to_json()
    got = Envelope.from_json(raw)
    assert got.type == "sys.ping"
    assert got.id == "id-1"


def test_register_payload():
    p = RegisterPayload(
        worker=Worker(
            id="wrk_1", alias="sum-1", version="1.0.0", tags=["nlp"],
            max_concurrency=4, cost_hint=1.0,
        ),
        tools=[Tool(name="summarize", description="d", inputSchema={"type": "object"})],
    )
    data = json.loads(p.model_dump_json())
    assert data["worker"]["alias"] == "sum-1"
    assert data["tools"][0]["inputSchema"]["type"] == "object"


def test_type_constant():
    assert TYPE_TASK_DISPATCH == "task.dispatch"
