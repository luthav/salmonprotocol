# Salmon Protocol — M2 (North MCP Federation) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the Gateway expose itself to consumers as a dynamic MCP server: federate every connected worker's tools as `alias__tool`, route MCP tool-calls down to the owning worker via the existing `gateway.Dispatch` seam, relay streaming progress, and emit `tools/list_changed` as workers join/leave.

**Architecture:** A new `internal/north` package wraps the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`). A `Federation` watches the gateway registry's change channel and reconciles the MCP server's tool set (AddTool/RemoveTools — the SDK auto-emits `tools/list_changed`). Each federated tool's handler calls `gateway.Dispatch` and maps the outcome to an MCP `CallToolResult`. The north endpoint is served over MCP Streamable HTTP at `/mcp`.

**Tech Stack:** Go 1.23, `github.com/modelcontextprotocol/go-sdk/mcp`, `github.com/google/jsonschema-go/jsonschema`. Builds on M1 (`internal/gateway`, `internal/session`, `internal/registry`, `pkg/salmonproto`).

> **SDK caveat:** Exact SDK symbol names below (e.g. `CallToolParamsRaw.GetProgressToken`, `NewInMemoryTransports`, `ProgressNotificationParams`) are from the SDK docs and may need a one-token adjustment against the pinned version. After `go get`, run `go doc github.com/modelcontextprotocol/go-sdk/mcp <Symbol>` to confirm; the structure of the plan does not change.

---

## File Structure

```
internal/north/federation.go      # Federation: registry-driven tool reconciliation + routing
internal/north/federation_test.go # in-memory MCP client tests (list, call, list_changed, progress)
cmd/salmon-gateway/main.go        # MODIFY: mount Streamable HTTP /mcp + start Federation.Run
```

Package is named `north` (dir `internal/north`) — deliberately NOT `mcp`, to avoid shadowing the SDK's `mcp` package import.

### Federation public surface (defined in Task 1, used throughout)

```go
package north

// New builds a Federation bound to a gateway and a fresh MCP server.
func New(gw *gateway.Gateway) *Federation

func (f *Federation) Server() *mcp.Server          // for the Streamable HTTP handler
func (f *Federation) Reconcile()                   // diff registry vs current MCP tools
func (f *Federation) Run(ctx context.Context)      // Reconcile on every registry change
```

Tool naming: `toolName(alias, tool) = alias + "__" + tool`.

---

## Task 1: Federation skeleton + tool reconciliation (list)

**Files:**
- Create: `internal/north/federation.go`
- Test: `internal/north/federation_test.go`

- [ ] **Step 1: Add the SDK dependency**

```bash
cd /home/vuong/projects/salmonprotocol
go get github.com/modelcontextprotocol/go-sdk/mcp@latest
go get github.com/google/jsonschema-go/jsonschema@latest
```
Expected: both modules added to `go.mod`.

- [ ] **Step 2: Write the failing test** (admit a worker via an in-memory session, expect the federated tool to appear over a real MCP client)

`internal/north/federation_test.go`:
```go
package north

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// admitFakeWorker binds a session whose responder echoes a fixed result and
// optional progress. Returns the gateway with the worker admitted.
func admitFakeWorker(t *testing.T, gw *gateway.Gateway, alias, tool string, withProgress bool) {
	t.Helper()
	out := make(chan salmonproto.Envelope, 16)
	sess := session.New(alias, out)
	rp := salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-" + alias, Alias: alias, MaxConcurrency: 4},
		Tools:  []salmonproto.Tool{{Name: tool, Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}},
	}
	if err := gw.Admit(rp, sess); err != nil {
		t.Fatalf("admit: %v", err)
	}
	go func() {
		for env := range out {
			if env.Type != salmonproto.TypeTaskDispatch {
				continue
			}
			var dp salmonproto.DispatchPayload
			_ = json.Unmarshal(env.Payload, &dp)
			if withProgress {
				prog, _ := json.Marshal(salmonproto.ProgressPayload{TaskID: dp.TaskID, Progress: 0.5})
				sess.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskProgress, Payload: prog})
			}
			res, _ := json.Marshal(salmonproto.ResultPayload{TaskID: dp.TaskID, Result: json.RawMessage(`{"echo":"hi"}`)})
			sess.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskResult, Payload: res})
		}
	}()
}

func connectClient(t *testing.T, ctx context.Context, f *Federation, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := f.Server().Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-consumer", Version: "v0"}, opts)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	return cs
}

func TestFederationListsNamespacedTool(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", "echo", false)

	f := New(gw)
	f.Reconcile()

	cs := connectClient(t, ctx, f, nil)
	defer cs.Close()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	found := false
	for _, n := range names {
		if n == "echo-1__echo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected echo-1__echo in %v", names)
	}
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/north/ -run TestFederationLists -v`
Expected: FAIL — undefined `New`, `Federation`.

- [ ] **Step 4: Write minimal implementation**

`internal/north/federation.go`:
```go
package north

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// Federation exposes the gateway's connected workers as a single dynamic MCP server.
type Federation struct {
	gw      *gateway.Gateway
	server  *mcp.Server
	mu      sync.Mutex
	current map[string]bool // set of MCP tool names currently registered
}

func New(gw *gateway.Gateway) *Federation {
	return &Federation{
		gw:      gw,
		server:  mcp.NewServer(&mcp.Implementation{Name: "salmon-gateway", Version: "v0.1.0"}, nil),
		current: make(map[string]bool),
	}
}

func (f *Federation) Server() *mcp.Server { return f.server }

func toolName(alias, tool string) string { return alias + "__" + tool }

// Reconcile diffs the registry's federated tool set against what the MCP server
// currently exposes, adding new tools and removing departed ones. AddTool /
// RemoveTools cause the SDK to emit tools/list_changed to connected clients.
func (f *Federation) Reconcile() {
	type desiredTool struct {
		alias string
		tool  salmonproto.Tool
	}
	desired := map[string]desiredTool{}
	for _, e := range f.gw.Registry().List() {
		for _, t := range e.Tools {
			desired[toolName(e.Worker.Alias, t.Name)] = desiredTool{alias: e.Worker.Alias, tool: t}
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	for name, d := range desired {
		if !f.current[name] {
			f.addTool(name, d.alias, d.tool)
			f.current[name] = true
		}
	}
	var remove []string
	for name := range f.current {
		if _, ok := desired[name]; !ok {
			remove = append(remove, name)
			delete(f.current, name)
		}
	}
	if len(remove) > 0 {
		f.server.RemoveTools(remove...)
	}
}

func (f *Federation) addTool(name, alias string, t salmonproto.Tool) {
	var schema jsonschema.Schema
	if len(t.InputSchema) > 0 {
		_ = json.Unmarshal(t.InputSchema, &schema)
	}
	mcpTool := &mcp.Tool{Name: name, Description: t.Description, InputSchema: &schema}
	toolName := t.Name
	f.server.AddTool(mcpTool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return f.dispatch(ctx, alias, toolName, req)
	})
}

// Run reconciles once, then on every registry change until ctx is cancelled.
func (f *Federation) Run(ctx context.Context) {
	ch := f.gw.Registry().Subscribe()
	f.Reconcile()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			f.Reconcile()
		}
	}
}
```

(`dispatch` is added in Task 2 — this task will not compile its handler call yet. To keep Task 1 green in isolation, add a temporary stub at the bottom of `federation.go`; Task 2 replaces it.)

Temporary stub (delete in Task 2):
```go
func (f *Federation) dispatch(ctx context.Context, alias, tool string, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "stub"}}}, nil
}
```

- [ ] **Step 5: Run test to verify it passes**

Run: `go test ./internal/north/ -run TestFederationLists -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/north/ go.mod go.sum && git commit -m "feat(north): federate worker tools onto a dynamic MCP server"
```

---

## Task 2: Tool-call routing (Dispatch → CallToolResult)

**Files:**
- Modify: `internal/north/federation.go` (replace the `dispatch` stub)
- Test: `internal/north/federation_test.go` (add call tests)

- [ ] **Step 1: Write the failing tests**

Append to `internal/north/federation_test.go`:
```go
func TestFederationCallRoutesToWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", "echo", false)
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer cs.Close()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo-1__echo",
		Arguments: map[string]any{"text": "hi"},
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error: %+v", res.Content)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok || tc.Text != `{"echo":"hi"}` {
		t.Fatalf("unexpected content: %#v", res.Content[0])
	}
}

func TestFederationCallUnavailableWorkerIsError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", "echo", false)
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer cs.Close()

	// Remove the worker after the tool is exposed; the cached MCP tool still
	// routes by alias but the session is gone -> IsError result.
	gw.Release("echo-1")

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo-1__echo", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call returned transport error, expected IsError result: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected IsError result for unavailable worker")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/north/ -run TestFederationCall -v`
Expected: FAIL — stub returns "stub", not the routed result.

- [ ] **Step 3: Replace the `dispatch` stub with the real implementation**

In `internal/north/federation.go`, delete the temporary stub and add:
```go
func (f *Federation) dispatch(ctx context.Context, alias, tool string, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input json.RawMessage = req.Params.Arguments
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}

	oc, err := f.gw.Dispatch(ctx, alias, tool, input, nil)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	if oc.Err != nil {
		return errorResult(oc.Err.Code + ": " + oc.Err.Message), nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(oc.Result)}}}, nil
}

func errorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}
```

> Note on `req.Params.Arguments`: in the non-generic `ToolHandler`, `req.Params` is the raw params type whose `Arguments` field is `json.RawMessage`. If the pinned SDK names it differently, adapt the single access expression; the routing logic is unchanged.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/north/ -run TestFederationCall -v`
Expected: PASS (both call tests).

- [ ] **Step 5: Commit**

```bash
git add internal/north/ && git commit -m "feat(north): route MCP tool-calls to workers via gateway.Dispatch"
```

---

## Task 3: Dynamic tools/list_changed

**Files:**
- Test: `internal/north/federation_test.go` (add list_changed test)

`Federation.Run` already calls `Reconcile` on registry changes, and `AddTool`/`RemoveTools` auto-emit `tools/list_changed`. This task proves it end-to-end.

- [ ] **Step 1: Write the failing test**

Append to `internal/north/federation_test.go`:
```go
func TestFederationEmitsListChangedOnJoin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))

	f := New(gw)
	go f.Run(ctx)

	changed := make(chan struct{}, 4)
	opts := &mcp.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			changed <- struct{}{}
		},
	}
	cs := connectClient(t, ctx, f, opts)
	defer cs.Close()

	// Admit a worker AFTER the client connected -> client should get list_changed.
	admitFakeWorker(t, gw, "echo-1", "echo", false)

	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("no tools/list_changed notification after worker joined")
	}
}
```

- [ ] **Step 2: Run test to verify it fails or passes**

Run: `go test ./internal/north/ -run TestFederationEmitsListChanged -v`
Expected: PASS if `Run` + SDK auto-notify work; if FAIL because the change channel race (client connecting vs Reconcile), the fix is in Step 3.

- [ ] **Step 3: If needed, ensure Run reconciles after subscription**

`Run` subscribes BEFORE its first `Reconcile`, so a worker admitted after `go f.Run(ctx)` always lands on the channel. No code change is expected; if the test is flaky, add a short `time.Sleep(50*time.Millisecond)` after `connectClient` in the test (not in production code) to ensure the client session is fully initialized before the admit. Keep production code unchanged.

- [ ] **Step 4: Confirm green**

Run: `go test ./internal/north/ -v`
Expected: PASS (all federation tests so far).

- [ ] **Step 5: Commit**

```bash
git add internal/north/ && git commit -m "test(north): verify tools/list_changed on worker join"
```

---

## Task 4: Streaming progress relay

**Files:**
- Modify: `internal/north/federation.go` (`dispatch` passes an onProgress that calls NotifyProgress)
- Test: `internal/north/federation_test.go` (progress test)

- [ ] **Step 1: Write the failing test**

Append to `internal/north/federation_test.go`:
```go
func TestFederationRelaysProgress(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", "echo", true) // emits progress 0.5
	f := New(gw)
	f.Reconcile()

	progresses := make(chan float64, 8)
	opts := &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			progresses <- req.Params.Progress
		},
	}
	cs := connectClient(t, ctx, f, opts)
	defer cs.Close()

	_, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo-1__echo",
		Arguments: map[string]any{"text": "hi"},
		Meta:      mcp.Meta{"progressToken": "tok-1"},
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	select {
	case p := <-progresses:
		if p != 0.5 {
			t.Fatalf("expected progress 0.5, got %v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no progress relayed to consumer")
	}
}
```

> The progress-token plumbing (`Meta{"progressToken": ...}` on the client call, `GetProgressToken()` on the server request) is SDK-specific. Confirm the exact field/method with `go doc` after `go get`; the relay logic is what this task delivers.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/north/ -run TestFederationRelaysProgress -v`
Expected: FAIL — current `dispatch` passes `nil` onProgress, so no notification fires.

- [ ] **Step 3: Wire progress relay into `dispatch`**

Replace `f.gw.Dispatch(ctx, alias, tool, input, nil)` in `dispatch` with a progress-forwarding callback:
```go
	token := req.Params.GetProgressToken()
	onProgress := func(p salmonproto.ProgressPayload) {
		if token == nil {
			return
		}
		params := &mcp.ProgressNotificationParams{ProgressToken: token, Progress: p.Progress, Message: p.Message}
		if p.Total != nil {
			params.Total = *p.Total
		}
		_ = req.Session.NotifyProgress(ctx, params)
	}
	oc, err := f.gw.Dispatch(ctx, alias, tool, input, onProgress)
```
Add the import `"github.com/salmonprotocol/gateway/pkg/salmonproto"` if not already present.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/north/ -run TestFederationRelaysProgress -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/north/ && git commit -m "feat(north): relay worker task progress as MCP progress notifications"
```

---

## Task 5: Serve north over Streamable HTTP + wire into gateway

**Files:**
- Modify: `cmd/salmon-gateway/main.go`
- Modify: `README.md` (note `/mcp` endpoint)

- [ ] **Step 1: Mount the MCP Streamable HTTP handler and start the Federation**

In `cmd/salmon-gateway/main.go`, after `mux.Handle("/salmon", ws.NewServer(gw))`, add:
```go
	fed := north.New(gw)
	go fed.Run(context.Background())
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fed.Server() }, nil)
	mux.Handle("/mcp", mcpHandler)
```
Add imports:
```go
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/salmonprotocol/gateway/internal/north"
```

- [ ] **Step 2: Build**

Run: `go build ./...`
Expected: builds clean.

- [ ] **Step 3: Smoke test the binary** (gateway starts and serves /mcp)

```bash
SALMON_DEBUG=1 SALMON_ADDR=:8porttbd SALMON_ALLOWLIST=/dev/stdin ...
```
Instead, run the existing integration suite which already exercises the south path, then verify the gateway boots with the new route:
```bash
printf '{}' > /tmp/allow.json
SALMON_ADDR=:8181 SALMON_ALLOWLIST=/tmp/allow.json timeout 2 go run ./cmd/salmon-gateway &
sleep 1
curl -s -o /dev/null -w "%{http_code}\n" -X POST http://127.0.0.1:8181/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"c","version":"0"}}}'
```
Expected: a non-000 HTTP status (200/202) — the MCP endpoint is live. (Exact MCP HTTP semantics vary; any successful HTTP response proves the route is mounted.)

- [ ] **Step 4: Update README**

In `README.md`, change the north arrow note from "(north, M2)" to live, and add under "Run the gateway": `north MCP endpoint served at /mcp (Streamable HTTP)`. Update the Roadmap: mark M2 done.

- [ ] **Step 5: Full suite + commit**

Run: `make test` (M1 suite must stay green; north unit tests run under `go test ./...`).
Expected: all PASS.
```bash
git add -A && git commit -m "feat(north): serve federated MCP server over Streamable HTTP at /mcp; M2 complete"
```

---

## Self-Review Notes

**Spec coverage (M2 portion of §5):** Streamable HTTP transport ✓(T5) · tools federation + `alias__tool` namespacing ✓(T1) · route by alias to worker session ✓(T2) · progress relay → MCP progress ✓(T4) · dynamic `tools/list_changed` ✓(T3) · `WORKER_UNAVAILABLE`/error mapping → IsError ✓(T2). MCP **resources** (`salmon://workers`) and `resources/list_changed` are explicitly **M3**, not here.

**Placeholder scan:** No TBD. Task 1 intentionally ships a temporary `dispatch` stub that Task 2 replaces — called out explicitly in both tasks so it is not a hidden gap. SDK-symbol caveats are flagged where the exact name is uncertain, with a `go doc` verification step.

**Type consistency:** `toolName(alias, tool)` defined T1, used T1–T4. `Federation.New/Server/Reconcile/Run` stable across tasks. `dispatch(ctx, alias, tool, *mcp.CallToolRequest)` signature stable T1(stub)→T2→T4. `gateway.Dispatch(ctx, alias, tool, json.RawMessage, session.ProgressFunc)` matches the M1 seam. `salmonproto.ProgressPayload{Progress float64, Total *float64, Message string}` matches M1 Task 2.

**Known risk:** Progress-token plumbing (T4) and the raw-arguments accessor (T2) are the two SDK-version-sensitive spots. Both are isolated to single expressions and have `go doc` verification steps; the surrounding logic is version-independent.
