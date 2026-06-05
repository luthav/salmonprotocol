# Salmon Protocol — M1 (South + Foundation) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the south half of Salmon Protocol — a Go gateway that authenticates self-registering Python workers over WebSocket (ed25519 challenge-response), holds their context (MCP tools + metadata) in a dynamic registry, and dispatches RPC tasks with streaming progress; plus the reference Python client library.

**Architecture:** Shared JSON wire format (`salmonproto` in Go, `protocol.py` in Python). Gateway exposes a programmatic `Dispatch(alias, tool, input, onProgress)` API — the seam that M2's MCP server will call. North (MCP) is out of scope for M1 and is simulated by a Go test acting as the consumer.

**Tech Stack:** Go 1.22+ (stdlib `crypto/ed25519`, `github.com/coder/websocket`), Python 3.12 (`uv`, `pydantic` v2, `websockets`, `cryptography`, `pytest`, `pytest-asyncio`).

---

## File Structure

**Gateway (Go) — module `github.com/salmonprotocol/gateway`:**
```
go.mod
cmd/salmon-gateway/main.go        # entrypoint + config load
pkg/salmonproto/envelope.go       # Envelope struct + (de)serialize
pkg/salmonproto/messages.go       # payload structs + type constants
internal/auth/auth.go             # Authenticator interface
internal/auth/pubkey.go           # PubkeyAuthenticator (ed25519 + allowlist)
internal/registry/registry.go     # dynamic worker+tools registry + change events
internal/session/session.go       # per-connection task correlation
internal/transport/ws/server.go   # south WebSocket server, handshake wiring
internal/gateway/gateway.go       # Dispatch API (seam for M2)
```

**Client (Python) — package `salmon`, project dir `clients/python/`:**
```
clients/python/pyproject.toml
clients/python/salmon/__init__.py
clients/python/salmon/protocol.py # pydantic envelope + message models
clients/python/salmon/auth.py     # ed25519 keypair + sign
clients/python/salmon/transport.py# websockets connection, send/recv loop
clients/python/salmon/worker.py   # Worker, @tool decorator, dispatch loop, progress
clients/python/examples/echo_worker.py
clients/python/tests/...
```

**Cross-language integration:**
```
tests/integration/test_south_e2e.py  # spins Go gateway + Python worker
tests/integration/conftest.py
```

### Wire format (authoritative for M1)

Envelope:
```json
{ "v": 1, "type": "<string>", "id": "<uuid>", "corr": "<uuid|null>", "ts": <int>, "payload": { } }
```

Message types and payloads:
- `conn.hello` → `{ "worker_id": str, "alias": str, "pubkey": str(b64), "proto_versions": [1] }`
- `conn.challenge` → `{ "nonce": str(b64), "server_versions": [1] }`
- `conn.auth` → `{ "signature": str(b64) }`  (signature over raw decoded nonce bytes)
- `conn.welcome` → `{ "session_id": str, "heartbeat_interval_s": int }`
- `conn.reject` → `{ "code": str, "reason": str }`
- `worker.register` → `{ "worker": Worker, "tools": [Tool] }`
- `worker.welcome` → `{}`
- `worker.reject` → `{ "code": str, "reason": str }`
- `task.dispatch` → `{ "task_id": str, "tool": str, "input": object, "progress_token": str|null }`
- `task.progress` → `{ "task_id": str, "progress": number, "total": number|null, "message": str|null }`
- `task.result` → `{ "task_id": str, "result": object }`  (MCP CallToolResult content shape)
- `task.error` → `{ "task_id": str, "code": str, "message": str, "data": object|null }`
- `task.cancel` → `{ "task_id": str, "reason": str }`
- `sys.ping` / `sys.pong` → `{}`

`Worker` = `{ "id": str, "alias": str, "version": str, "tags": [str], "max_concurrency": int, "cost_hint": number }`
`Tool` = `{ "name": str, "description": str, "inputSchema": object }` (MCP tool schema)

Allowlist file (`workers.allowlist.json`): `{ "<worker_id>": "<base64 ed25519 pubkey>" }`

Task error codes: `TIMEOUT`, `TOOL_ERROR`, `CANCELLED`, `BAD_INPUT`, `INTERNAL`.
Conn/admission reject codes: `AUTH_FAILED`, `UNKNOWN_WORKER`, `BAD_SIGNATURE`, `VERSION_UNSUPPORTED`, `ALIAS_TAKEN`.

---

## Task 0: Project scaffolding & toolchain

**Files:**
- Create: `go.mod`, `clients/python/pyproject.toml`, `.gitignore`, `README.md`

- [ ] **Step 1: Verify/install Go**

Run: `go version`
If "command not found", install Go 1.22+:
```bash
curl -fsSL https://go.dev/dl/go1.22.5.linux-amd64.tar.gz -o /tmp/go.tgz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf /tmp/go.tgz
export PATH=$PATH:/usr/local/go/bin && echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.zshrc
```
Expected: `go version go1.22.5 linux/amd64`

- [ ] **Step 2: Init git + gitignore**

```bash
cd /home/vuong/projects/salmonprotocol
git init
printf '%s\n' '/bin/' 'salmon-gateway' '__pycache__/' '.venv/' '*.pyc' '.pytest_cache/' '/tmp/' > .gitignore
```

- [ ] **Step 3: Init Go module**

```bash
cd /home/vuong/projects/salmonprotocol
go mod init github.com/salmonprotocol/gateway
go get github.com/coder/websocket@latest
go get github.com/google/uuid@latest
```
Expected: `go.mod` created with the websocket + uuid dependencies.

- [ ] **Step 4: Init Python project**

```bash
cd /home/vuong/projects/salmonprotocol/clients/python
uv init --name salmon --lib --python 3.12 .
uv add pydantic websockets cryptography
uv add --dev pytest pytest-asyncio
```
Then enable asyncio auto mode — append to `clients/python/pyproject.toml`:
```toml
[tool.pytest.ini_options]
asyncio_mode = "auto"
```
Expected: `pyproject.toml` + `.venv` created.

- [ ] **Step 5: Commit**

```bash
cd /home/vuong/projects/salmonprotocol
git add -A && git commit -m "chore: scaffold Go gateway module and Python client project"
```

---

## Task 1: Go envelope (`salmonproto`)

**Files:**
- Create: `pkg/salmonproto/envelope.go`
- Test: `pkg/salmonproto/envelope_test.go`

- [ ] **Step 1: Write the failing test**

```go
package salmonproto

import "testing"

func TestEnvelopeRoundTrip(t *testing.T) {
	e := Envelope{V: 1, Type: "sys.ping", ID: "id-1", Ts: 1730000000, Payload: []byte(`{}`)}
	raw, err := Encode(e)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := Decode(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Type != "sys.ping" || got.ID != "id-1" || got.V != 1 {
		t.Fatalf("mismatch: %+v", got)
	}
}

func TestDecodeRejectsBadJSON(t *testing.T) {
	if _, err := Decode([]byte("not json")); err == nil {
		t.Fatal("expected error for bad json")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/salmonproto/ -run TestEnvelope -v`
Expected: FAIL — undefined `Envelope`, `Encode`, `Decode`.

- [ ] **Step 3: Write minimal implementation**

```go
package salmonproto

import "encoding/json"

// Envelope is the single-frame JSON wrapper for every Salmon message.
type Envelope struct {
	V       int             `json:"v"`
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Corr    string          `json:"corr,omitempty"`
	Ts      int64           `json:"ts"`
	Payload json.RawMessage `json:"payload"`
}

func Encode(e Envelope) ([]byte, error) { return json.Marshal(e) }

func Decode(raw []byte) (Envelope, error) {
	var e Envelope
	err := json.Unmarshal(raw, &e)
	return e, err
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/salmonproto/ -run TestEnvelope -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/salmonproto/ && git commit -m "feat(proto): add Salmon envelope encode/decode"
```

---

## Task 2: Go message payloads & type constants

**Files:**
- Create: `pkg/salmonproto/messages.go`
- Test: `pkg/salmonproto/messages_test.go`

- [ ] **Step 1: Write the failing test**

```go
package salmonproto

import (
	"encoding/json"
	"testing"
)

func TestRegisterPayloadRoundTrip(t *testing.T) {
	p := RegisterPayload{
		Worker: Worker{ID: "wrk_1", Alias: "sum-1", Version: "1.0.0", Tags: []string{"nlp"}, MaxConcurrency: 4, CostHint: 1.0},
		Tools:  []Tool{{Name: "summarize", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	}
	raw, _ := json.Marshal(p)
	var got RegisterPayload
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Worker.Alias != "sum-1" || got.Tools[0].Name != "summarize" {
		t.Fatalf("mismatch: %+v", got)
	}
}

func TestTypeConstants(t *testing.T) {
	if TypeTaskDispatch != "task.dispatch" || TypeConnHello != "conn.hello" {
		t.Fatal("type constant mismatch")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/salmonproto/ -run "TestRegister|TestType" -v`
Expected: FAIL — undefined types/constants.

- [ ] **Step 3: Write minimal implementation**

```go
package salmonproto

import "encoding/json"

const (
	TypeConnHello     = "conn.hello"
	TypeConnChallenge = "conn.challenge"
	TypeConnAuth      = "conn.auth"
	TypeConnWelcome   = "conn.welcome"
	TypeConnReject    = "conn.reject"

	TypeWorkerRegister = "worker.register"
	TypeWorkerWelcome  = "worker.welcome"
	TypeWorkerReject   = "worker.reject"
	TypeWorkerUpdate   = "worker.update"
	TypeWorkerGoodbye  = "worker.goodbye"

	TypeTaskDispatch = "task.dispatch"
	TypeTaskProgress = "task.progress"
	TypeTaskResult   = "task.result"
	TypeTaskError    = "task.error"
	TypeTaskCancel   = "task.cancel"

	TypeSysPing  = "sys.ping"
	TypeSysPong  = "sys.pong"
	TypeSysError = "sys.error"
)

type Worker struct {
	ID             string   `json:"id"`
	Alias          string   `json:"alias"`
	Version        string   `json:"version"`
	Tags           []string `json:"tags"`
	MaxConcurrency int      `json:"max_concurrency"`
	CostHint       float64  `json:"cost_hint"`
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type HelloPayload struct {
	WorkerID      string `json:"worker_id"`
	Alias         string `json:"alias"`
	Pubkey        string `json:"pubkey"`
	ProtoVersions []int  `json:"proto_versions"`
}

type ChallengePayload struct {
	Nonce          string `json:"nonce"`
	ServerVersions []int  `json:"server_versions"`
}

type AuthPayload struct {
	Signature string `json:"signature"`
}

type WelcomePayload struct {
	SessionID          string `json:"session_id"`
	HeartbeatIntervalS int    `json:"heartbeat_interval_s"`
}

type RejectPayload struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

type RegisterPayload struct {
	Worker Worker `json:"worker"`
	Tools  []Tool `json:"tools"`
}

type DispatchPayload struct {
	TaskID        string          `json:"task_id"`
	Tool          string          `json:"tool"`
	Input         json.RawMessage `json:"input"`
	ProgressToken string          `json:"progress_token,omitempty"`
}

type ProgressPayload struct {
	TaskID   string   `json:"task_id"`
	Progress float64  `json:"progress"`
	Total    *float64 `json:"total,omitempty"`
	Message  string   `json:"message,omitempty"`
}

type ResultPayload struct {
	TaskID string          `json:"task_id"`
	Result json.RawMessage `json:"result"`
}

type TaskErrorPayload struct {
	TaskID  string          `json:"task_id"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type CancelPayload struct {
	TaskID string `json:"task_id"`
	Reason string `json:"reason"`
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/salmonproto/ -v`
Expected: PASS (all proto tests).

- [ ] **Step 5: Commit**

```bash
git add pkg/salmonproto/ && git commit -m "feat(proto): add message payload types and type constants"
```

---

## Task 3: Python protocol models

**Files:**
- Create: `clients/python/salmon/protocol.py`
- Test: `clients/python/tests/test_protocol.py`

- [ ] **Step 1: Write the failing test**

```python
import json
from salmon.protocol import Envelope, RegisterPayload, Worker, Tool, TYPE_TASK_DISPATCH


def test_envelope_round_trip():
    e = Envelope(v=1, type="sys.ping", id="id-1", ts=1730000000, payload={})
    raw = e.to_json()
    got = Envelope.from_json(raw)
    assert got.type == "sys.ping"
    assert got.id == "id-1"


def test_register_payload():
    p = RegisterPayload(
        worker=Worker(id="wrk_1", alias="sum-1", version="1.0.0", tags=["nlp"],
                      max_concurrency=4, cost_hint=1.0),
        tools=[Tool(name="summarize", description="d", inputSchema={"type": "object"})],
    )
    data = json.loads(p.model_dump_json())
    assert data["worker"]["alias"] == "sum-1"
    assert data["tools"][0]["inputSchema"]["type"] == "object"


def test_type_constant():
    assert TYPE_TASK_DISPATCH == "task.dispatch"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd clients/python && uv run pytest tests/test_protocol.py -v`
Expected: FAIL — `ModuleNotFoundError`/import errors.

- [ ] **Step 3: Write minimal implementation**

```python
"""Salmon Protocol wire models (must match Go pkg/salmonproto)."""
from __future__ import annotations

from typing import Any, Optional
from pydantic import BaseModel, Field

TYPE_CONN_HELLO = "conn.hello"
TYPE_CONN_CHALLENGE = "conn.challenge"
TYPE_CONN_AUTH = "conn.auth"
TYPE_CONN_WELCOME = "conn.welcome"
TYPE_CONN_REJECT = "conn.reject"
TYPE_WORKER_REGISTER = "worker.register"
TYPE_WORKER_WELCOME = "worker.welcome"
TYPE_WORKER_REJECT = "worker.reject"
TYPE_WORKER_UPDATE = "worker.update"
TYPE_WORKER_GOODBYE = "worker.goodbye"
TYPE_TASK_DISPATCH = "task.dispatch"
TYPE_TASK_PROGRESS = "task.progress"
TYPE_TASK_RESULT = "task.result"
TYPE_TASK_ERROR = "task.error"
TYPE_TASK_CANCEL = "task.cancel"
TYPE_SYS_PING = "sys.ping"
TYPE_SYS_PONG = "sys.pong"
TYPE_SYS_ERROR = "sys.error"


class Envelope(BaseModel):
    v: int = 1
    type: str
    id: str
    corr: Optional[str] = None
    ts: int
    payload: dict[str, Any] = Field(default_factory=dict)

    def to_json(self) -> str:
        return self.model_dump_json(exclude_none=True)

    @classmethod
    def from_json(cls, raw: str | bytes) -> "Envelope":
        return cls.model_validate_json(raw)


class Worker(BaseModel):
    id: str
    alias: str
    version: str = "1.0.0"
    tags: list[str] = Field(default_factory=list)
    max_concurrency: int = 1
    cost_hint: float = 1.0


class Tool(BaseModel):
    name: str
    description: str
    inputSchema: dict[str, Any]


class RegisterPayload(BaseModel):
    worker: Worker
    tools: list[Tool]
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd clients/python && uv run pytest tests/test_protocol.py -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add clients/python/ && git commit -m "feat(client): add Python protocol models matching Go wire format"
```

---

## Task 4: Python ed25519 auth

**Files:**
- Create: `clients/python/salmon/auth.py`
- Test: `clients/python/tests/test_auth.py`

- [ ] **Step 1: Write the failing test**

```python
import base64
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from salmon.auth import KeyPair


def test_sign_verifies_with_pubkey():
    kp = KeyPair.generate()
    nonce = b"\x01\x02\x03\x04random-nonce"
    sig_b64 = kp.sign(base64.b64encode(nonce).decode())

    pub = Ed25519PublicKey.from_public_bytes(base64.b64decode(kp.pubkey_b64()))
    pub.verify(base64.b64decode(sig_b64), nonce)  # raises if bad


def test_pubkey_b64_is_32_bytes():
    kp = KeyPair.generate()
    assert len(base64.b64decode(kp.pubkey_b64())) == 32


def test_seed_round_trip():
    kp = KeyPair.generate()
    kp2 = KeyPair.from_seed_b64(kp.seed_b64())
    assert kp2.pubkey_b64() == kp.pubkey_b64()
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd clients/python && uv run pytest tests/test_auth.py -v`
Expected: FAIL — `salmon.auth` missing.

- [ ] **Step 3: Write minimal implementation**

```python
"""ed25519 identity for Salmon workers."""
from __future__ import annotations

import base64
from cryptography.hazmat.primitives.asymmetric.ed25519 import (
    Ed25519PrivateKey,
    Ed25519PublicKey,
)
from cryptography.hazmat.primitives import serialization


class KeyPair:
    def __init__(self, private_key: Ed25519PrivateKey):
        self._priv = private_key

    @classmethod
    def generate(cls) -> "KeyPair":
        return cls(Ed25519PrivateKey.generate())

    @classmethod
    def from_seed_b64(cls, seed_b64: str) -> "KeyPair":
        seed = base64.b64decode(seed_b64)
        return cls(Ed25519PrivateKey.from_private_bytes(seed))

    def seed_b64(self) -> str:
        raw = self._priv.private_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PrivateFormat.Raw,
            encryption_algorithm=serialization.NoEncryption(),
        )
        return base64.b64encode(raw).decode()

    def pubkey_b64(self) -> str:
        raw = self._priv.public_key().public_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PublicFormat.Raw,
        )
        return base64.b64encode(raw).decode()

    def sign(self, nonce_b64: str) -> str:
        """Sign the raw bytes obtained by base64-decoding nonce_b64."""
        nonce = base64.b64decode(nonce_b64)
        sig = self._priv.sign(nonce)
        return base64.b64encode(sig).decode()
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd clients/python && uv run pytest tests/test_auth.py -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add clients/python/ && git commit -m "feat(client): add ed25519 KeyPair sign/pubkey/seed"
```

---

## Task 5: Go pubkey authenticator + allowlist

**Files:**
- Create: `internal/auth/auth.go`, `internal/auth/pubkey.go`
- Test: `internal/auth/pubkey_test.go`

- [ ] **Step 1: Write the failing test**

```go
package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func TestPubkeyVerifyAccepts(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	a := NewPubkeyAuthenticator(map[string]string{"wrk_1": pubB64})

	nonce := []byte("a-random-nonce-value-32-bytes!!")
	sig := ed25519.Sign(priv, nonce)
	ok, err := a.Verify("wrk_1", nonce, base64.StdEncoding.EncodeToString(sig))
	if err != nil || !ok {
		t.Fatalf("expected accept, got ok=%v err=%v", ok, err)
	}
}

func TestPubkeyVerifyRejectsUnknownWorker(t *testing.T) {
	a := NewPubkeyAuthenticator(map[string]string{})
	_, err := a.Verify("ghost", []byte("x"), "")
	if err == nil {
		t.Fatal("expected error for unknown worker")
	}
}

func TestPubkeyVerifyRejectsBadSignature(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	a := NewPubkeyAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(pub)})
	ok, _ := a.Verify("wrk_1", []byte("nonce"), base64.StdEncoding.EncodeToString([]byte("bad-sig")))
	if ok {
		t.Fatal("expected reject for bad signature")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/auth/ -v`
Expected: FAIL — undefined `NewPubkeyAuthenticator`.

- [ ] **Step 3: Write minimal implementation**

`internal/auth/auth.go`:
```go
package auth

// Authenticator verifies a worker's signed challenge. Pluggable; pubkey is the default.
type Authenticator interface {
	// Verify checks that sigB64 is a valid signature of nonce by workerID's key.
	Verify(workerID string, nonce []byte, sigB64 string) (bool, error)
}
```

`internal/auth/pubkey.go`:
```go
package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
)

type PubkeyAuthenticator struct {
	allowlist map[string]ed25519.PublicKey
}

func NewPubkeyAuthenticator(allowlistB64 map[string]string) *PubkeyAuthenticator {
	m := make(map[string]ed25519.PublicKey, len(allowlistB64))
	for id, b64 := range allowlistB64 {
		if raw, err := base64.StdEncoding.DecodeString(b64); err == nil && len(raw) == ed25519.PublicKeySize {
			m[id] = ed25519.PublicKey(raw)
		}
	}
	return &PubkeyAuthenticator{allowlist: m}
}

func (a *PubkeyAuthenticator) Verify(workerID string, nonce []byte, sigB64 string) (bool, error) {
	pub, ok := a.allowlist[workerID]
	if !ok {
		return false, fmt.Errorf("unknown worker: %s", workerID)
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return false, fmt.Errorf("bad signature encoding: %w", err)
	}
	return ed25519.Verify(pub, nonce, sig), nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/auth/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/auth/ && git commit -m "feat(auth): add pubkey authenticator with allowlist"
```

---

## Task 6: Go dynamic registry

**Files:**
- Create: `internal/registry/registry.go`
- Test: `internal/registry/registry_test.go`

- [ ] **Step 1: Write the failing test**

```go
package registry

import (
	"testing"

	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func entry(alias string) Entry {
	return Entry{
		Worker: salmonproto.Worker{ID: "id-" + alias, Alias: alias, MaxConcurrency: 2},
		Tools:  []salmonproto.Tool{{Name: "summarize"}},
	}
}

func TestAddAndGetByAlias(t *testing.T) {
	r := New()
	if err := r.Add(entry("sum-1")); err != nil {
		t.Fatal(err)
	}
	got, ok := r.GetByAlias("sum-1")
	if !ok || got.Worker.Alias != "sum-1" {
		t.Fatalf("expected to find sum-1, got ok=%v", ok)
	}
}

func TestAddRejectsDuplicateAlias(t *testing.T) {
	r := New()
	_ = r.Add(entry("sum-1"))
	if err := r.Add(entry("sum-1")); err == nil {
		t.Fatal("expected ALIAS_TAKEN error")
	}
}

func TestRemoveEmitsChangeEvent(t *testing.T) {
	r := New()
	events := r.Subscribe()
	_ = r.Add(entry("sum-1"))
	r.Remove("sum-1")
	count := 0
	for i := 0; i < 2; i++ {
		select {
		case <-events:
			count++
		default:
		}
	}
	if count < 2 {
		t.Fatalf("expected >=2 change events, got %d", count)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/registry/ -v`
Expected: FAIL — undefined `New`, `Entry`.

- [ ] **Step 3: Write minimal implementation**

```go
package registry

import (
	"fmt"
	"sync"

	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// Entry is the gateway's record of one connected worker.
type Entry struct {
	Worker   salmonproto.Worker
	Tools    []salmonproto.Tool
	InFlight int
}

type Registry struct {
	mu      sync.RWMutex
	byAlias map[string]*Entry
	subs    []chan struct{}
}

func New() *Registry {
	return &Registry{byAlias: make(map[string]*Entry)}
}

func (r *Registry) Add(e Entry) error {
	r.mu.Lock()
	if _, exists := r.byAlias[e.Worker.Alias]; exists {
		r.mu.Unlock()
		return fmt.Errorf("ALIAS_TAKEN: %s", e.Worker.Alias)
	}
	cp := e
	r.byAlias[e.Worker.Alias] = &cp
	r.mu.Unlock()
	r.notify()
	return nil
}

func (r *Registry) Remove(alias string) {
	r.mu.Lock()
	delete(r.byAlias, alias)
	r.mu.Unlock()
	r.notify()
}

func (r *Registry) GetByAlias(alias string) (Entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.byAlias[alias]
	if !ok {
		return Entry{}, false
	}
	return *e, true
}

// List returns a snapshot of all entries.
func (r *Registry) List() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Entry, 0, len(r.byAlias))
	for _, e := range r.byAlias {
		out = append(out, *e)
	}
	return out
}

// Subscribe returns a channel that receives a signal on every registry change.
func (r *Registry) Subscribe() <-chan struct{} {
	ch := make(chan struct{}, 16)
	r.mu.Lock()
	r.subs = append(r.subs, ch)
	r.mu.Unlock()
	return ch
}

func (r *Registry) notify() {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/registry/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/registry/ && git commit -m "feat(registry): add dynamic worker registry with change events"
```

---

## Task 7: Go session — outbound task tracking

**Files:**
- Create: `internal/session/session.go`
- Test: `internal/session/session_test.go`

This component represents one connected worker after admission. It owns the send channel and correlates dispatched tasks to their progress/result. The WS read/write loops (Task 8) feed it.

- [ ] **Step 1: Write the failing test**

```go
package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func TestDispatchReceivesResult(t *testing.T) {
	out := make(chan salmonproto.Envelope, 4)
	s := New("sum-1", out)

	resultCh := make(chan TaskOutcome, 1)
	go func() {
		oc, _ := s.Dispatch(context.Background(), "summarize", json.RawMessage(`{"text":"hi"}`), nil)
		resultCh <- oc
	}()

	disp := <-out
	if disp.Type != salmonproto.TypeTaskDispatch {
		t.Fatalf("expected dispatch, got %s", disp.Type)
	}
	var dp salmonproto.DispatchPayload
	_ = json.Unmarshal(disp.Payload, &dp)

	res, _ := json.Marshal(salmonproto.ResultPayload{TaskID: dp.TaskID, Result: json.RawMessage(`{"ok":true}`)})
	s.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskResult, Payload: res})

	select {
	case oc := <-resultCh:
		if oc.Err != nil {
			t.Fatalf("unexpected err: %v", oc.Err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatch did not return")
	}
}

func TestDispatchStreamsProgress(t *testing.T) {
	out := make(chan salmonproto.Envelope, 4)
	s := New("sum-1", out)
	seen := make(chan float64, 4)
	go func() {
		_, _ = s.Dispatch(context.Background(), "summarize",
			json.RawMessage(`{}`), func(p salmonproto.ProgressPayload) { seen <- p.Progress })
	}()
	disp := <-out
	var dp salmonproto.DispatchPayload
	_ = json.Unmarshal(disp.Payload, &dp)

	prog, _ := json.Marshal(salmonproto.ProgressPayload{TaskID: dp.TaskID, Progress: 0.5})
	s.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskProgress, Payload: prog})
	res, _ := json.Marshal(salmonproto.ResultPayload{TaskID: dp.TaskID, Result: json.RawMessage(`{}`)})
	s.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskResult, Payload: res})

	select {
	case got := <-seen:
		if got != 0.5 {
			t.Fatalf("expected progress 0.5, got %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no progress received")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/session/ -v`
Expected: FAIL — undefined `New`, `Dispatch`, `TaskOutcome`.

- [ ] **Step 3: Write minimal implementation**

```go
package session

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/google/uuid"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

type ProgressFunc func(salmonproto.ProgressPayload)

type TaskOutcome struct {
	Result json.RawMessage
	Err    *salmonproto.TaskErrorPayload
}

type pending struct {
	onProgress ProgressFunc
	done       chan TaskOutcome
}

// Session represents one admitted worker connection.
type Session struct {
	Alias string
	out   chan<- salmonproto.Envelope
	mu    sync.Mutex
	tasks map[string]*pending
}

func New(alias string, out chan<- salmonproto.Envelope) *Session {
	return &Session{Alias: alias, out: out, tasks: make(map[string]*pending)}
}

func (s *Session) Dispatch(ctx context.Context, tool string, input json.RawMessage, onProgress ProgressFunc) (TaskOutcome, error) {
	taskID := uuid.NewString()
	p := &pending{onProgress: onProgress, done: make(chan TaskOutcome, 1)}
	s.mu.Lock()
	s.tasks[taskID] = p
	s.mu.Unlock()

	payload, _ := json.Marshal(salmonproto.DispatchPayload{TaskID: taskID, Tool: tool, Input: input})
	s.out <- salmonproto.Envelope{V: 1, Type: salmonproto.TypeTaskDispatch, ID: uuid.NewString(), Payload: payload}

	select {
	case oc := <-p.done:
		return oc, nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.tasks, taskID)
		s.mu.Unlock()
		return TaskOutcome{}, ctx.Err()
	}
}

// HandleInbound routes a worker->gateway message to the waiting task.
func (s *Session) HandleInbound(e salmonproto.Envelope) {
	switch e.Type {
	case salmonproto.TypeTaskProgress:
		var pp salmonproto.ProgressPayload
		if json.Unmarshal(e.Payload, &pp) == nil {
			s.mu.Lock()
			p := s.tasks[pp.TaskID]
			s.mu.Unlock()
			if p != nil && p.onProgress != nil {
				p.onProgress(pp)
			}
		}
	case salmonproto.TypeTaskResult:
		var rp salmonproto.ResultPayload
		if json.Unmarshal(e.Payload, &rp) == nil {
			s.finish(rp.TaskID, TaskOutcome{Result: rp.Result})
		}
	case salmonproto.TypeTaskError:
		var ep salmonproto.TaskErrorPayload
		if json.Unmarshal(e.Payload, &ep) == nil {
			s.finish(ep.TaskID, TaskOutcome{Err: &ep})
		}
	}
}

func (s *Session) finish(taskID string, oc TaskOutcome) {
	s.mu.Lock()
	p := s.tasks[taskID]
	delete(s.tasks, taskID)
	s.mu.Unlock()
	if p != nil {
		p.done <- oc
	}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/session/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/session/ go.mod go.sum && git commit -m "feat(session): add task dispatch correlation with progress streaming"
```

---

## Task 8: Go south WebSocket server + handshake

**Files:**
- Create: `internal/gateway/gateway.go`, `internal/transport/ws/server.go`
- Test: `internal/transport/ws/server_test.go`

The gateway wires together auth + registry + sessions. The WS server runs the handshake FSM per connection, then pumps frames between the socket and the session.

- [ ] **Step 1: Write `internal/gateway/gateway.go` first (no test of its own; covered via ws tests)**

```go
package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/registry"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

type Gateway struct {
	auth     auth.Authenticator
	reg      *registry.Registry
	mu       sync.RWMutex
	sessions map[string]*session.Session // alias -> session
}

func New(a auth.Authenticator) *Gateway {
	return &Gateway{auth: a, reg: registry.New(), sessions: make(map[string]*session.Session)}
}

func (g *Gateway) Auth() auth.Authenticator   { return g.auth }
func (g *Gateway) Registry() *registry.Registry { return g.reg }

func (g *Gateway) Admit(rp salmonproto.RegisterPayload, s *session.Session) error {
	if err := g.reg.Add(registry.Entry{Worker: rp.Worker, Tools: rp.Tools}); err != nil {
		return err
	}
	g.mu.Lock()
	g.sessions[rp.Worker.Alias] = s
	g.mu.Unlock()
	return nil
}

func (g *Gateway) Release(alias string) {
	g.mu.Lock()
	delete(g.sessions, alias)
	g.mu.Unlock()
	g.reg.Remove(alias)
}

// Dispatch is the seam M2's MCP server calls. Routes by alias to the worker session.
func (g *Gateway) Dispatch(ctx context.Context, alias, tool string, input json.RawMessage, onProgress session.ProgressFunc) (session.TaskOutcome, error) {
	g.mu.RLock()
	s, ok := g.sessions[alias]
	g.mu.RUnlock()
	if !ok {
		return session.TaskOutcome{}, fmt.Errorf("WORKER_UNAVAILABLE: %s", alias)
	}
	return s.Dispatch(ctx, tool, input, onProgress)
}
```

- [ ] **Step 2: Write the failing test (handshake happy path with a raw WS client)**

```go
package ws

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func TestHandshakeAdmitsValidWorker(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{
		"wrk_1": base64.StdEncoding.EncodeToString(pub),
	}))
	srv := httptest.NewServer(NewServer(gw))
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"salmon.v1"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")

	send := func(typ string, payload any) {
		b, _ := json.Marshal(payload)
		env := salmonproto.Envelope{V: 1, Type: typ, ID: "x", Payload: b}
		raw, _ := salmonproto.Encode(env)
		_ = c.Write(ctx, websocket.MessageText, raw)
	}
	recv := func() salmonproto.Envelope {
		_, data, _ := c.Read(ctx)
		e, _ := salmonproto.Decode(data)
		return e
	}

	send(salmonproto.TypeConnHello, salmonproto.HelloPayload{
		WorkerID: "wrk_1", Alias: "sum-1",
		Pubkey: base64.StdEncoding.EncodeToString(pub), ProtoVersions: []int{1},
	})
	ch := recv()
	if ch.Type != salmonproto.TypeConnChallenge {
		t.Fatalf("expected challenge, got %s", ch.Type)
	}
	var cp salmonproto.ChallengePayload
	_ = json.Unmarshal(ch.Payload, &cp)
	nonce, _ := base64.StdEncoding.DecodeString(cp.Nonce)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, nonce))
	send(salmonproto.TypeConnAuth, salmonproto.AuthPayload{Signature: sig})

	if recv().Type != salmonproto.TypeConnWelcome {
		t.Fatal("expected conn.welcome")
	}

	send(salmonproto.TypeWorkerRegister, salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "wrk_1", Alias: "sum-1", MaxConcurrency: 2},
		Tools:  []salmonproto.Tool{{Name: "summarize", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	})
	if recv().Type != salmonproto.TypeWorkerWelcome {
		t.Fatal("expected worker.welcome")
	}

	if _, ok := gw.Registry().GetByAlias("sum-1"); !ok {
		t.Fatal("worker not in registry after admission")
	}
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/transport/ws/ -v`
Expected: FAIL — undefined `NewServer`.

- [ ] **Step 4: Write minimal implementation**

`internal/transport/ws/server.go`:
```go
package ws

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

const heartbeatIntervalS = 20

type Server struct{ gw *gateway.Gateway }

func NewServer(gw *gateway.Gateway) *Server { return &Server{gw: gw} }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"salmon.v1"}})
	if err != nil {
		return
	}
	defer c.Close(websocket.StatusInternalError, "closing")
	s.handle(r.Context(), c)
}

func (s *Server) write(ctx context.Context, c *websocket.Conn, typ string, payload any) error {
	b, _ := json.Marshal(payload)
	env := salmonproto.Envelope{V: 1, Type: typ, ID: uuid.NewString(), Ts: time.Now().Unix(), Payload: b}
	raw, _ := salmonproto.Encode(env)
	return c.Write(ctx, websocket.MessageText, raw)
}

func (s *Server) read(ctx context.Context, c *websocket.Conn) (salmonproto.Envelope, error) {
	_, data, err := c.Read(ctx)
	if err != nil {
		return salmonproto.Envelope{}, err
	}
	return salmonproto.Decode(data)
}

func (s *Server) handle(ctx context.Context, c *websocket.Conn) {
	// --- AUTHENTICATING ---
	hello, err := s.read(ctx, c)
	if err != nil || hello.Type != salmonproto.TypeConnHello {
		return
	}
	var hp salmonproto.HelloPayload
	_ = json.Unmarshal(hello.Payload, &hp)

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)
	_ = s.write(ctx, c, salmonproto.TypeConnChallenge, salmonproto.ChallengePayload{
		Nonce: base64.StdEncoding.EncodeToString(nonce), ServerVersions: []int{1},
	})

	authMsg, err := s.read(ctx, c)
	if err != nil || authMsg.Type != salmonproto.TypeConnAuth {
		return
	}
	var ap salmonproto.AuthPayload
	_ = json.Unmarshal(authMsg.Payload, &ap)
	ok, err := s.gw.Auth().Verify(hp.WorkerID, nonce, ap.Signature)
	if err != nil || !ok {
		_ = s.write(ctx, c, salmonproto.TypeConnReject, salmonproto.RejectPayload{Code: "AUTH_FAILED", Reason: "signature/identity rejected"})
		return
	}
	_ = s.write(ctx, c, salmonproto.TypeConnWelcome, salmonproto.WelcomePayload{
		SessionID: uuid.NewString(), HeartbeatIntervalS: heartbeatIntervalS,
	})

	// --- ADMISSION ---
	regMsg, err := s.read(ctx, c)
	if err != nil || regMsg.Type != salmonproto.TypeWorkerRegister {
		return
	}
	var rp salmonproto.RegisterPayload
	_ = json.Unmarshal(regMsg.Payload, &rp)

	out := make(chan salmonproto.Envelope, 32)
	sess := session.New(rp.Worker.Alias, out)
	if err := s.gw.Admit(rp, sess); err != nil {
		_ = s.write(ctx, c, salmonproto.TypeWorkerReject, salmonproto.RejectPayload{Code: "ALIAS_TAKEN", Reason: err.Error()})
		return
	}
	defer s.gw.Release(rp.Worker.Alias)
	_ = s.write(ctx, c, salmonproto.TypeWorkerWelcome, struct{}{})

	// --- ACTIVE: pump out->socket and socket->session ---
	go func() {
		for env := range out {
			env.Ts = time.Now().Unix()
			raw, _ := salmonproto.Encode(env)
			if c.Write(ctx, websocket.MessageText, raw) != nil {
				return
			}
		}
	}()

	for {
		env, err := s.read(ctx, c)
		if err != nil {
			return
		}
		switch env.Type {
		case salmonproto.TypeSysPing:
			_ = s.write(ctx, c, salmonproto.TypeSysPong, struct{}{})
		default:
			sess.HandleInbound(env)
		}
	}
}
```

- [ ] **Step 5: Run test to verify it passes**

Run: `go test ./internal/transport/ws/ -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/ && git commit -m "feat(ws): add south WebSocket server with pubkey handshake and admission"
```

---

## Task 9: Go end-to-end dispatch test (consumer simulated)

**Files:**
- Test: `internal/transport/ws/dispatch_test.go`

Proves the M2 seam: after admission, a Go caller invokes `gw.Dispatch(...)` and the (raw WS) worker receives `task.dispatch`, streams progress, returns a result.

- [ ] **Step 1: Write the test + helpers**

```go
package ws

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func writeEnv(ctx context.Context, c *websocket.Conn, typ string, payload any) {
	b, _ := json.Marshal(payload)
	env := salmonproto.Envelope{V: 1, Type: typ, ID: "w", Payload: b}
	raw, _ := salmonproto.Encode(env)
	_ = c.Write(ctx, websocket.MessageText, raw)
}

func admitWorker(t *testing.T, ctx context.Context, httpURL string, pub ed25519.PublicKey, priv ed25519.PrivateKey) *websocket.Conn {
	url := "ws" + strings.TrimPrefix(httpURL, "http")
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"salmon.v1"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	read := func() salmonproto.Envelope { _, d, _ := c.Read(ctx); e, _ := salmonproto.Decode(d); return e }
	writeEnv(ctx, c, salmonproto.TypeConnHello, salmonproto.HelloPayload{WorkerID: "wrk_1", Alias: "sum-1", Pubkey: base64.StdEncoding.EncodeToString(pub), ProtoVersions: []int{1}})
	ch := read()
	var cp salmonproto.ChallengePayload
	_ = json.Unmarshal(ch.Payload, &cp)
	nonce, _ := base64.StdEncoding.DecodeString(cp.Nonce)
	writeEnv(ctx, c, salmonproto.TypeConnAuth, salmonproto.AuthPayload{Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, nonce))})
	read() // welcome
	writeEnv(ctx, c, salmonproto.TypeWorkerRegister, salmonproto.RegisterPayload{Worker: salmonproto.Worker{ID: "wrk_1", Alias: "sum-1", MaxConcurrency: 2}, Tools: []salmonproto.Tool{{Name: "summarize", InputSchema: json.RawMessage(`{"type":"object"}`)}}})
	read() // worker.welcome
	return c
}

func TestDispatchEndToEnd(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(pub)}))
	srv := httptest.NewServer(NewServer(gw))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c := admitWorker(t, ctx, srv.URL, pub, priv)
	defer c.Close(websocket.StatusNormalClosure, "")

	go func() {
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			env, _ := salmonproto.Decode(data)
			if env.Type != salmonproto.TypeTaskDispatch {
				continue
			}
			var dp salmonproto.DispatchPayload
			_ = json.Unmarshal(env.Payload, &dp)
			writeEnv(ctx, c, salmonproto.TypeTaskProgress, salmonproto.ProgressPayload{TaskID: dp.TaskID, Progress: 0.5})
			writeEnv(ctx, c, salmonproto.TypeTaskResult, salmonproto.ResultPayload{TaskID: dp.TaskID, Result: json.RawMessage(`{"summary":"ok"}`)})
		}
	}()

	progresses := make(chan float64, 4)
	oc, err := gw.Dispatch(ctx, "sum-1", "summarize", json.RawMessage(`{"text":"hello"}`),
		func(p salmonproto.ProgressPayload) { progresses <- p.Progress })
	if err != nil {
		t.Fatalf("dispatch err: %v", err)
	}
	if oc.Err != nil {
		t.Fatalf("task error: %+v", oc.Err)
	}
	if string(oc.Result) != `{"summary":"ok"}` {
		t.Fatalf("unexpected result: %s", oc.Result)
	}
	select {
	case p := <-progresses:
		if p != 0.5 {
			t.Fatalf("expected progress 0.5, got %v", p)
		}
	case <-time.After(time.Second):
		t.Fatal("no progress received")
	}
}
```

- [ ] **Step 2: Run test to verify it passes**

Run: `go test ./internal/transport/ws/ -run TestDispatchEndToEnd -v`
Expected: PASS (implementation from Task 8 already supports this).

- [ ] **Step 3: Commit**

```bash
git add internal/transport/ws/ && git commit -m "test(ws): end-to-end dispatch with simulated consumer"
```

---

## Task 10: Python transport (connection + send/recv)

**Files:**
- Create: `clients/python/salmon/transport.py`
- Test: `clients/python/tests/test_transport.py`

- [ ] **Step 1: Write the failing test**

```python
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd clients/python && uv run pytest tests/test_transport.py -v`
Expected: FAIL — `salmon.transport` missing.

- [ ] **Step 3: Write minimal implementation**

```python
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
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd clients/python && uv run pytest tests/test_transport.py -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add clients/python/ && git commit -m "feat(client): add Connection transport over websockets"
```

---

## Task 11: Python Worker + @tool + dispatch handler

**Files:**
- Create: `clients/python/salmon/worker.py`
- Test: `clients/python/tests/test_worker.py`

- [ ] **Step 1: Write the failing test**

```python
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd clients/python && uv run pytest tests/test_worker.py -v`
Expected: FAIL — `salmon.worker` missing.

- [ ] **Step 3: Write minimal implementation**

```python
"""Salmon Worker: declare context (tools) and serve dispatched tasks."""
from __future__ import annotations

import inspect
from dataclasses import dataclass
from typing import Any, Awaitable, Callable

from .protocol import (
    Tool, RegisterPayload, Worker as WorkerSpec,
    TYPE_TASK_RESULT, TYPE_TASK_PROGRESS, TYPE_TASK_ERROR,
)
from .transport import Connection
from .auth import KeyPair

_PY_TO_JSON = {str: "string", int: "integer", float: "number", bool: "boolean"}


@dataclass
class _Registered:
    fn: Callable[..., Awaitable[Any]]
    tool: Tool


class Worker:
    def __init__(self, worker_id: str, alias: str, version: str = "1.0.0",
                 tags: list[str] | None = None, max_concurrency: int = 1,
                 cost_hint: float = 1.0, keypair: KeyPair | None = None):
        self.spec = WorkerSpec(id=worker_id, alias=alias, version=version,
                               tags=tags or [], max_concurrency=max_concurrency,
                               cost_hint=cost_hint)
        self.keypair = keypair or KeyPair.generate()
        self._tools: dict[str, _Registered] = {}

    def tool(self, description: str = ""):
        def deco(fn: Callable[..., Awaitable[Any]]):
            schema = self._schema_from_signature(fn)
            self._tools[fn.__name__] = _Registered(
                fn=fn, tool=Tool(name=fn.__name__, description=description, inputSchema=schema))
            return fn
        return deco

    def _schema_from_signature(self, fn) -> dict[str, Any]:
        props: dict[str, Any] = {}
        required: list[str] = []
        for name, p in inspect.signature(fn).parameters.items():
            json_type = _PY_TO_JSON.get(p.annotation, "string")
            props[name] = {"type": json_type}
            if p.default is inspect.Parameter.empty:
                required.append(name)
        return {"type": "object", "properties": props, "required": required}

    def list_tools(self) -> list[Tool]:
        return [r.tool for r in self._tools.values()]

    def register_payload(self) -> RegisterPayload:
        return RegisterPayload(worker=self.spec, tools=self.list_tools())

    async def emit_progress(self, conn: Connection, task_id: str, progress: float,
                            total: float | None = None, message: str | None = None) -> None:
        payload: dict[str, Any] = {"task_id": task_id, "progress": progress}
        if total is not None:
            payload["total"] = total
        if message is not None:
            payload["message"] = message
        await conn.send(TYPE_TASK_PROGRESS, payload)

    async def _handle_dispatch(self, conn: Connection, env) -> None:
        task_id = env.payload["task_id"]
        tool_name = env.payload["tool"]
        args = env.payload.get("input", {})
        reg = self._tools.get(tool_name)
        if reg is None:
            await conn.send(TYPE_TASK_ERROR, {"task_id": task_id, "code": "TOOL_ERROR",
                                              "message": f"unknown tool {tool_name}"})
            return
        try:
            result = await reg.fn(**args)
            await conn.send(TYPE_TASK_RESULT, {"task_id": task_id, "result": result})
        except TypeError as e:
            await conn.send(TYPE_TASK_ERROR, {"task_id": task_id, "code": "BAD_INPUT", "message": str(e)})
        except Exception as e:  # noqa: BLE001
            await conn.send(TYPE_TASK_ERROR, {"task_id": task_id, "code": "TOOL_ERROR", "message": str(e)})
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd clients/python && uv run pytest tests/test_worker.py -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add clients/python/ && git commit -m "feat(client): add Worker with @tool decorator and dispatch handler"
```

---

## Task 12: Worker connect/run loop + gateway entrypoint

**Files:**
- Modify: `clients/python/salmon/worker.py` (add run loop)
- Create: `cmd/salmon-gateway/main.go`
- Test: `clients/python/tests/test_worker_run.py`

- [ ] **Step 1: Write the failing test for the run loop**

```python
import base64
import asyncio
import pytest
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from salmon.protocol import (
    Envelope, TYPE_CONN_HELLO, TYPE_CONN_CHALLENGE, TYPE_CONN_AUTH,
    TYPE_CONN_WELCOME, TYPE_WORKER_REGISTER, TYPE_WORKER_WELCOME,
)
from salmon.worker import Worker


class _StopLoop(Exception):
    pass


class ScriptWS:
    """Plays the gateway side of the handshake against the worker."""
    def __init__(self):
        self.sent: list[str] = []
        self._inbox: asyncio.Queue[str] = asyncio.Queue()
        self.nonce = b"0123456789abcdef0123456789abcdef"

    async def send(self, data: str):
        self.sent.append(data)
        env = Envelope.from_json(data)
        if env.type == TYPE_CONN_HELLO:
            await self._reply(TYPE_CONN_CHALLENGE,
                              {"nonce": base64.b64encode(self.nonce).decode(), "server_versions": [1]})
        elif env.type == TYPE_CONN_AUTH:
            await self._reply(TYPE_CONN_WELCOME, {"session_id": "s1", "heartbeat_interval_s": 20})
        elif env.type == TYPE_WORKER_REGISTER:
            await self._reply(TYPE_WORKER_WELCOME, {})
            raise _StopLoop()

    async def _reply(self, type: str, payload: dict):
        self._inbox.put_nowait(Envelope(type=type, id="g", ts=1, payload=payload).to_json())

    async def recv(self) -> str:
        return await self._inbox.get()


async def test_connect_runs_handshake_and_registers():
    w = Worker(worker_id="wrk_1", alias="sum-1")

    @w.tool(description="d")
    async def summarize(text: str) -> dict:
        return {"summary": text}

    ws = ScriptWS()
    with pytest.raises(_StopLoop):
        await w._run_with_ws(ws)

    sent_types = [Envelope.from_json(s).type for s in ws.sent]
    assert sent_types[0] == TYPE_CONN_HELLO
    assert TYPE_CONN_AUTH in sent_types
    assert TYPE_WORKER_REGISTER in sent_types
    auth_env = next(Envelope.from_json(s) for s in ws.sent if Envelope.from_json(s).type == TYPE_CONN_AUTH)
    pub = Ed25519PublicKey.from_public_bytes(base64.b64decode(w.keypair.pubkey_b64()))
    pub.verify(base64.b64decode(auth_env.payload["signature"]), ws.nonce)
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd clients/python && uv run pytest tests/test_worker_run.py -v`
Expected: FAIL — `_run_with_ws` missing.

- [ ] **Step 3: Add run loop to `worker.py`**

Add these imports at the top of `worker.py`:
```python
import websockets
from .protocol import (
    TYPE_CONN_HELLO, TYPE_CONN_AUTH, TYPE_CONN_CHALLENGE, TYPE_CONN_WELCOME,
    TYPE_CONN_REJECT, TYPE_WORKER_REGISTER, TYPE_WORKER_WELCOME,
    TYPE_TASK_DISPATCH, TYPE_SYS_PING, TYPE_SYS_PONG,
)
```
Add this exception above `class Worker`:
```python
class WorkerError(Exception):
    pass
```
Add these methods to `Worker`:
```python
    async def connect_and_run(self, url: str) -> None:
        async with websockets.connect(url, subprotocols=["salmon.v1"]) as ws:
            await self._run_with_ws(ws)

    async def _run_with_ws(self, ws) -> None:
        conn = Connection(ws)
        await conn.send(TYPE_CONN_HELLO, {
            "worker_id": self.spec.id, "alias": self.spec.alias,
            "pubkey": self.keypair.pubkey_b64(), "proto_versions": [1],
        })
        ch = await conn.recv()
        if ch.type == TYPE_CONN_REJECT:
            raise WorkerError(f"rejected: {ch.payload}")
        if ch.type != TYPE_CONN_CHALLENGE:
            raise WorkerError(f"expected challenge, got {ch.type}")
        sig = self.keypair.sign(ch.payload["nonce"])
        await conn.send(TYPE_CONN_AUTH, {"signature": sig})
        welcome = await conn.recv()
        if welcome.type != TYPE_CONN_WELCOME:
            raise WorkerError(f"auth failed: {welcome.payload}")
        await conn.send(TYPE_WORKER_REGISTER, self.register_payload().model_dump())
        admit = await conn.recv()
        if admit.type != TYPE_WORKER_WELCOME:
            raise WorkerError(f"admission failed: {admit.payload}")
        await self._serve(conn)

    async def _serve(self, conn: Connection) -> None:
        while True:
            env = await conn.recv()
            if env.type == TYPE_TASK_DISPATCH:
                await self._handle_dispatch(conn, env)
            elif env.type == TYPE_SYS_PING:
                await conn.send(TYPE_SYS_PONG, {})
```

(Note: `ScriptWS` raises `_StopLoop` from inside `send` during register; it propagates out of `_run_with_ws` — that is the asserted behavior.)

- [ ] **Step 4: Run test to verify it passes**

Run: `cd clients/python && uv run pytest tests/test_worker_run.py -v`
Expected: PASS.

- [ ] **Step 5: Write gateway `main.go`**

```go
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"

	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/gateway"
	ws "github.com/salmonprotocol/gateway/internal/transport/ws"
)

func main() {
	addr := os.Getenv("SALMON_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	allowPath := os.Getenv("SALMON_ALLOWLIST")
	if allowPath == "" {
		allowPath = "workers.allowlist.json"
	}
	raw, err := os.ReadFile(allowPath)
	if err != nil {
		log.Fatalf("read allowlist: %v", err)
	}
	var allow map[string]string
	if err := json.Unmarshal(raw, &allow); err != nil {
		log.Fatalf("parse allowlist: %v", err)
	}
	gw := gateway.New(auth.NewPubkeyAuthenticator(allow))
	mux := http.NewServeMux()
	mux.Handle("/salmon", ws.NewServer(gw))

	if os.Getenv("SALMON_DEBUG") == "1" {
		mux.HandleFunc("/debug/dispatch", func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Alias string          `json:"alias"`
				Tool  string          `json:"tool"`
				Input json.RawMessage `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			oc, err := gw.Dispatch(r.Context(), req.Alias, req.Tool, req.Input, nil)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			if oc.Err != nil {
				http.Error(w, oc.Err.Message, http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(oc.Result)
		})
	}

	log.Printf("salmon gateway listening on %s (south /salmon)", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
```

- [ ] **Step 6: Build & commit**

```bash
go build ./... && cd clients/python && uv run pytest -q && cd /home/vuong/projects/salmonprotocol
git add -A && git commit -m "feat: worker connect/run loop + gateway main entrypoint with debug dispatch"
```
Expected: build succeeds, all Python unit tests pass.

---

## Task 13: Cross-language integration test

**Files:**
- Create: `clients/python/examples/echo_worker.py`, `tests/integration/conftest.py`, `tests/integration/test_south_e2e.py`

Spins the real Go gateway binary + a real Python worker over loopback WebSocket, then drives a dispatch through the gateway's debug endpoint (which calls the `Dispatch` seam). Keypair determinism is pinned via a `SALMON_WORKER_KEY` seed so the allowlist (pubkey) and worker (private key) match.

- [ ] **Step 1: Write the echo worker example**

`clients/python/examples/echo_worker.py`:
```python
import asyncio
import os
from salmon.auth import KeyPair
from salmon.worker import Worker


def build_worker() -> Worker:
    seed = os.environ.get("SALMON_WORKER_KEY")
    kp = KeyPair.from_seed_b64(seed) if seed else KeyPair.generate()
    w = Worker(worker_id="wrk_1", alias="echo-1", keypair=kp)

    @w.tool(description="Echo text back")
    async def echo(text: str) -> dict:
        return {"echo": text}

    return w


async def main():
    w = build_worker()
    await w.connect_and_run(os.environ.get("SALMON_URL", "ws://127.0.0.1:8080/salmon"))


if __name__ == "__main__":
    asyncio.run(main())
```

- [ ] **Step 2: Write the fixture**

`tests/integration/conftest.py`:
```python
import base64
import json
import os
import socket
import subprocess
import time
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]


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
    # 1. Generate a fixed keypair (seed) so allowlist pubkey == worker key.
    gen = subprocess.run(
        ["uv", "run", "python", "-c",
         "from salmon.auth import KeyPair; kp=KeyPair.generate(); "
         "print(kp.seed_b64()); print(kp.pubkey_b64())"],
        cwd=ROOT / "clients/python", capture_output=True, text=True, check=True)
    seed_b64, pubkey_b64 = gen.stdout.strip().splitlines()

    # 2. Build gateway binary.
    subprocess.run(["go", "build", "-o", str(tmp_path / "gw"), "./cmd/salmon-gateway"],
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
```

- [ ] **Step 3: Write the failing integration test**

`tests/integration/test_south_e2e.py`:
```python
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
```

- [ ] **Step 4: Run the integration test**

Run: `cd /home/vuong/projects/salmonprotocol && uv run --project clients/python pytest tests/integration/ -v -m integration`
Expected: PASS — `body["echo"] == "hello salmon"`, proving Go gateway ↔ Python worker end-to-end.

- [ ] **Step 5: Commit**

```bash
git add -A && git commit -m "test(integration): cross-language south e2e (Go gateway + Python worker)"
```

---

## Task 14: README + Makefile + final green

**Files:**
- Create: `Makefile`; update `README.md`

- [ ] **Step 1: Write Makefile**

```makefile
.PHONY: test test-go test-py test-int build
build:
	go build ./...
test-go:
	go test ./...
test-py:
	cd clients/python && uv run pytest -q
test-int:
	uv run --project clients/python pytest tests/integration/ -m integration -v
test: test-go test-py test-int
```

- [ ] **Step 2: Write README**

Document: the three roles (worker/gateway/consumer), how to run the gateway (`SALMON_ALLOWLIST=workers.allowlist.json go run ./cmd/salmon-gateway`), how to write a worker (point at `clients/python/examples/echo_worker.py`), the wire format reference (link to the spec), and the M1/M2/M3 roadmap. Keep it under 150 lines.

- [ ] **Step 3: Register the `integration` marker** — append to `clients/python/pyproject.toml` (and create a root `pytest.ini` for the integration dir):

Create `pytest.ini` at repo root:
```ini
[pytest]
markers =
    integration: cross-language tests that spawn the gateway and a worker
```

- [ ] **Step 4: Run the full suite**

Run: `make test`
Expected: all Go tests PASS, all Python unit tests PASS, integration test PASS.

- [ ] **Step 5: Commit**

```bash
git add -A && git commit -m "docs: add README and Makefile; M1 south foundation complete"
```

---

## Self-Review Notes

**Spec coverage (M1 portion of §9):** pubkey auth ✓(T5,T8) · register context = MCP tools + metadata ✓(T2,T3,T11) · task dispatch + streaming progress ✓(T7,T9,T11) · registry động ✓(T6) · Python client lib ✓(T3,T4,T10,T11,T12) · examples ✓(T13) · cross-language integration ✓(T13) · `Dispatch` seam for M2 ✓(T8). Heartbeat: ping/pong handled (T8,T12); full timeout-eviction deferred to M3 polish (noted in spec §9). North MCP server, resources, `list_changed`, tool namespacing → M2/M3 (separate plans, per §9).

**Placeholder scan:** No TBD/TODO. Every code step contains full code. README content (T14 S2) is described rather than verbatim — acceptable, it is prose documentation, not code.

**Type consistency:** `Envelope`/payload field names identical across Go (`salmonproto`) and Python (`protocol.py`). `Dispatch(ctx, alias, tool, input, onProgress)` signature consistent T7→T8→T9→T13. `KeyPair.sign(nonce_b64)` signs decoded bytes; Go `Verify` checks against raw nonce — consistent (T4,T5,T8). `from_seed_b64`/`seed_b64` defined in T4, used in T13. `_handle_dispatch`/`_run_with_ws`/`_serve` defined T11/T12, used consistently.

**Known plan risk:** Task 13 keypair determinism between allowlist (pubkey) and worker (private key) — pinned via `SALMON_WORKER_KEY` seed env generated once in the fixture. The 1.5s sleep for admission is a timing assumption; if flaky, replace with a poll on `salmon://workers` once M3's resource listing exists.
