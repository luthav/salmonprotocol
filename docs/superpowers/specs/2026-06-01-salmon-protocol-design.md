# Salmon Protocol — Design Spec

- **Status:** Draft (approved for planning)
- **Date:** 2026-06-01
- **Authors:** Salmon Protocol team

## 1. Mục tiêu & phi mục tiêu

### Mục tiêu
Salmon là một giao thức cho hệ agentic, kết nối **client (worker)** với một **gateway** trung tâm và chia sẻ *context* của client (spec + tools) lên gateway. Gateway federate context của mọi worker đang kết nối và expose ra cho **consumer** dưới dạng một **MCP server động**.

Mô hình ẩn dụ: nhân viên (worker) chủ động "nộp đơn" lên công ty (gateway); công ty xác thực và nhận/từ chối; nếu nhận, worker trở thành một resource và công ty (qua consumer ở trên) điều phối công việc dựa trên năng lực (spec + tools) của worker.

Yêu cầu chất lượng: chuẩn chỉ, hiệu năng tốt, dễ mở rộng tính năng và ngôn ngữ về sau.

### Phi mục tiêu (MVP)
- Gateway **không chứa business logic**, không capability-matching, không orchestration. Trí tuệ điều phối nằm ở consumer (thường là LLM/MCP client).
- Không persistence/durable queue, không multi-gateway clustering trong MVP.
- Không JWT/mTLS, không transport SSE/WS cho north trong MVP (chỉ chừa interface).

## 2. Ba vai

| Vai | Hướng | Trách nhiệm |
|---|---|---|
| **Worker** (client) | south | Chủ động kết nối lên gateway, xác thực, đăng ký *context* (MCP tools + metadata), thực thi task, stream progress. Có library riêng mỗi ngôn ngữ. |
| **Gateway** | trung tâm | Hạ tầng thuần: xác thực, giữ registry context động, expose như MCP server ở north, forward tool-call xuống worker, relay progress/result lên. Zero business logic. |
| **Consumer** (controller) | north | MCP client bình thường; đọc tools + resources (context) từ gateway và quyết định gọi tool nào. Toàn bộ orchestration nằm ở đây. |

```
   ┌─────────────┐   MCP (Streamable HTTP)   ┌──────────────────────┐   Salmon / WebSocket   ┌──────────┐
   │  Consumer    │◄─────── north ──────────►│       GATEWAY (Go)     │◄────── south ────────►│ Worker    │
   │ (LLM/MCP     │  tools + resources +     │  registry + forward    │  pubkey auth +         │ (Python   │
   │  client)     │  list_changed (động)     │  (no business logic)   │  register + dispatch   │  lib)     │
   └─────────────┘                          └──────────────────────┘                        └──────────┘
                                                       ▲ nhiều worker đồng thời
```

## 3. Quyết định công nghệ

| Hạng mục | Quyết định |
|---|---|
| South transport | WebSocket, subprotocol `salmon.v1` |
| North transport | MCP **Streamable HTTP** (mở SSE/WebSocket sau) |
| Gateway lang | **Go** (concurrency cao, official MCP Go SDK, 1 binary) |
| Client lib đầu tiên | **Python** (gần hệ AI agent) |
| Auth | Pluggable; provider mặc định = **public-key challenge-response** (ed25519) |
| Tool schema | Tái dùng **MCP tool schema** (`name`, `description`, `inputSchema`) |
| Tool federation | Namespacing theo **worker alias**: `alias__tool` |
| Task semantics | RPC + **streaming progress** |
| Dispatch/matching | KHÔNG ở gateway; consumer/LLM quyết định |

## 4. South — giao thức Salmon (Worker ↔ Gateway)

### 4.1 Message envelope
Mọi message là một khung JSON:
```json
{ "v": 1, "type": "task.dispatch", "id": "uuid", "corr": "uuid|null", "ts": 1730000000, "payload": { } }
```
- `v`: phiên bản protocol (int).
- `type`: định danh message (namespaced, xem 4.4).
- `id`: id duy nhất của message này.
- `corr`: correlation id — id của message mà message này đáp lại (null nếu khởi xướng).
- `ts`: unix epoch seconds.
- `payload`: nội dung theo từng `type`.

### 4.2 Vòng đời kết nối (state machine)
```
CONNECTING → AUTHENTICATING → ADMISSION → ACTIVE → DRAINING → CLOSED
```
1. **CONNECTING** — Worker mở WebSocket, negotiate subprotocol `salmon.v1`. Sai subprotocol/version → đóng.
2. **AUTHENTICATING** — handshake pubkey (4.3).
3. **ADMISSION** — Worker gửi `worker.register`; gateway chạy admission policy (allowlist + hook) → `worker.welcome` hoặc `worker.reject` (kèm lý do, code).
4. **ACTIVE** — nhận `task.dispatch`, phát `task.progress*`, trả `task.result`/`task.error`. `sys.ping`/`sys.pong` giữ liveness.
5. **DRAINING** — hai chiều: worker xin nghỉ (ngừng nhận task mới, hoàn tất task đang chạy) hoặc gateway cho nghỉ. Gửi `worker.goodbye`.
6. **CLOSED** — đóng kết nối; task dang dở → fail + thông báo list_changed lên north.

### 4.3 Auth — public-key challenge-response (provider mặc định)
Tiền đề: public key của worker được đăng ký trước với gateway (allowlist cấu hình/out-of-band).

```
Worker → conn.hello   { worker_id, alias, pubkey, proto_versions:[1] }
Gateway→ conn.challenge{ nonce, server_versions:[1] }          # nonce ngẫu nhiên, có TTL
Worker → conn.auth     { signature }                            # sig = sign(privkey, nonce)
Gateway→ conn.welcome  { session_id, heartbeat_interval_s }     # verify chữ ký + allowlist
        | conn.reject   { code, reason }
```
- Thuật toán chữ ký: **ed25519**.
- Nonce một lần, TTL ngắn (vd 30s) chống replay.
- `Authenticator` là interface pluggable; pubkey là provider mặc định. (JWT/mTLS để sau.)

### 4.4 Các loại message
- `conn.*` — `hello`, `challenge`, `auth`, `welcome`, `reject`
- `worker.*` — `register`, `welcome`, `reject`, `update`, `goodbye`
- `task.*` — `dispatch`, `progress`, `result`, `error`, `cancel`
- `sys.*` — `ping`, `pong`, `error`

### 4.5 Register context — `worker.register`
```json
{
  "worker": {
    "id": "wrk_3f2a",
    "alias": "summarizer-1",
    "version": "1.2.0",
    "tags": ["nlp", "gpu"],
    "max_concurrency": 4,
    "cost_hint": 1.0
  },
  "tools": [
    {
      "name": "summarize",
      "description": "Summarize a document",
      "inputSchema": { "type": "object", "properties": { "text": { "type": "string" } }, "required": ["text"] }
    }
  ]
}
```
- `tools[]` tuân thủ **MCP tool schema** (interop với hệ MCP).
- Metadata điều phối Salmon nằm ở `worker`: `alias` (dùng cho namespacing, phải duy nhất trong gateway), `tags`, `max_concurrency`, `cost_hint`.
- `worker.update` mang cùng cấu trúc để thay đổi spec/tools lúc runtime → kích hoạt `*_list_changed` lên north.

### 4.6 Task — RPC + streaming progress
```
Gateway→ task.dispatch { task_id, tool, input, progress_token? }
Worker → task.progress { task_id, progress, total?, message? }   # 0..n lần
Worker → task.result   { task_id, result }                       # MCP CallToolResult content
        | task.error    { task_id, code, message, data? }
Gateway→ task.cancel   { task_id, reason }                        # huỷ task đang chạy
```
- Worker bận (đạt `max_concurrency`) khi gateway định dispatch → gateway từ chối ở north bằng `NO_CAPACITY` (không queue trong MVP).
- Mã lỗi task: `TIMEOUT`, `TOOL_ERROR`, `CANCELLED`, `BAD_INPUT`, `INTERNAL`.

### 4.7 Liveness
WS ping/pong theo `heartbeat_interval_s`. Thiếu pong quá ngưỡng (vd 2 chu kỳ) → coi worker chết → loại khỏi registry → `*_list_changed`.

## 5. North — Gateway như một MCP server động

### 5.1 Transport & capabilities
- Transport: **MCP Streamable HTTP**.
- Capabilities công bố: `tools` (listChanged), `resources` (listChanged, subscribe), `logging` (tùy chọn).

### 5.2 Tools federation + namespacing
- Tên tool expose lên MCP = `"{alias}__{tool}"` (vd `summarizer-1__summarize`).
- `description`, `inputSchema` lấy nguyên từ worker.
- Gateway parse prefix `alias__` để route tool-call về đúng worker session.
- Alias trùng → reject worker thứ hai ở ADMISSION (`code=ALIAS_TAKEN`).

### 5.3 Resources — context của worker
- `salmon://workers` — list mọi worker (alias, id, version, tags, tools[], status, in_flight, max_concurrency).
- `salmon://workers/{alias}` — chi tiết một worker.
- Hỗ trợ `resources/subscribe` để consumer theo dõi thay đổi của một worker.

### 5.4 Tính động (dynamic context)
Khi worker join/leave/update/chết:
- `notifications/tools/list_changed`
- `notifications/resources/list_changed` (và `resources/updated` cho resource đã subscribe)

### 5.5 Routing một tool-call (north → south → north)
```
Consumer  → CallTool { name:"summarizer-1__summarize", arguments:{...}, progressToken }
Gateway   : parse alias → tìm session → task.dispatch { tool:"summarize", input:arguments, progress_token }
Worker    → task.progress*        → Gateway → notifications/progress { progressToken, progress, total }
Worker    → task.result           → Gateway → CallToolResult { content }
          | task.error            → Gateway → CallToolResult { isError:true, content:[error] }
```
- Worker không tồn tại/đã rớt → MCP error `WORKER_UNAVAILABLE`.
- Worker bận → MCP error `NO_CAPACITY`.

## 6. Kiến trúc module

### 6.1 Gateway (Go)
```
cmd/salmon-gateway/        # entrypoint, config
internal/transport/ws/     # south WebSocket server (đọc/ghi khung, lifecycle conn)
internal/session/          # connection FSM + heartbeat
internal/auth/             # Authenticator interface + PubkeyAuthenticator (ed25519)
internal/registry/         # registry động worker+tools, phát change events
internal/mcp/              # north MCP server (official Go SDK), tools/resources/notifications
internal/router/           # north tool-call → south dispatch, relay progress/result, in-flight tracking
pkg/salmonproto/           # wire message types + envelope (de)serialize
```
Concurrency: 1 goroutine đọc + 1 goroutine ghi mỗi connection; registry bảo vệ bằng mutex/RWMutex; change events qua channel/fan-out tới MCP layer.

### 6.2 Client library (Python)
```
salmon/protocol.py   # pydantic models khớp envelope + message types
salmon/transport.py  # websockets connection, send/recv loop
salmon/auth.py       # ed25519 keypair, ký challenge
salmon/worker.py     # Worker, @tool decorator, khai báo context/spec, dispatch loop, progress API
examples/            # worker mẫu + script chạy
tests/               # unit + integration
```
asyncio toàn bộ. `@tool` decorator đăng ký handler + sinh `inputSchema` (từ type hints/pydantic). Progress qua callback/async generator.

## 7. Xử lý lỗi & độ bền
- Auth fail / vi phạm protocol → `sys.error` + close-code chuẩn hóa.
- Task lỗi → `task.error` (mã ở 4.6); map sang MCP `isError`.
- Worker rớt khi đang chạy task → task fail → `*_list_changed` lên north.
- Reconnect: worker kết nối lại + re-register (session mới, cùng `worker_id`/`alias`) → registry cập nhật → `*_list_changed`.
- Heartbeat timeout → loại worker.

## 8. Kiểm thử (TDD)
- **Unit (Python):** (de)serialize envelope/messages, ký ed25519, `@tool` schema generation.
- **Unit (Go):** registry add/remove/update + change events, router namespacing & routing, pubkey auth verify, FSM transitions.
- **Integration cross-language:** chạy Gateway (Go) + Worker (Python) qua loopback WebSocket + một MCP client gọi north → end-to-end:
  1. handshake + admission,
  2. tool-call → dispatch → result,
  3. streaming progress,
  4. `list_changed` khi worker join/leave/update,
  5. NO_CAPACITY / WORKER_UNAVAILABLE.
  Đây là bằng chứng tính đa ngôn ngữ của protocol.

## 9. Phạm vi MVP & milestone

**Trong phạm vi:** pubkey auth (pluggable), register context (MCP tools + metadata), task dispatch + streaming progress, heartbeat, drain/reconnect, registry động, north MCP server (Streamable HTTP) với tools federation + namespacing + resources + list_changed, routing/forwarding, Python client lib, examples, test (unit + cross-language integration), spec này.

**Để sau (chỉ chừa interface):** queue/backpressure nâng cao, persistence/durable queue, multi-gateway clustering, JWT/mTLS auth providers, north transport SSE/WebSocket, client libs ngôn ngữ khác, observability/metrics dashboard, task retry policy.

**Milestone đề xuất cho implement:**
- **M1 — South + nền tảng:** pubkey auth, register, dispatch + streaming, heartbeat, `pkg/salmonproto`, Python client core, Go gateway core, integration test với consumer giả lập (Go).
- **M2 — North MCP:** federate tools + namespacing + routing + progress relay, MCP client integration test.
- **M3 — Context & động:** MCP resources (`salmon://workers`), `list_changed`/`resources/updated`, reconnect polish, hoàn thiện end-to-end test.

## 10. Quyết định đã chốt
- **Allowlist pubkey:** dùng **file cấu hình** cho MVP (vd `workers.allowlist` dạng YAML/JSON, map `worker_id → pubkey` kèm metadata tùy chọn). API đăng ký động để sau.
- **Danh tính worker:** `worker_id` do **worker tự sinh**; **pubkey là danh tính thật**. Gateway verify chữ ký challenge bằng pubkey và đối chiếu `worker_id → pubkey` trong allowlist. Reconnect dùng cùng `worker_id`/pubkey.

## 11. Câu hỏi mở
- (chưa có) — các điểm còn lại sẽ phát sinh trong quá trình lập plan.
