# Salmon Protocol — M3 (Context Resources + Liveness) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Expose per-worker context as MCP **resources** (`salmon://workers` + `salmon://workers/{alias}`) with dynamic `resources/list_changed`, and add server-side **heartbeat eviction** so dead workers are removed from the registry.

**Architecture:** Extend `internal/north.Federation` to reconcile resources alongside tools (AddResource/RemoveResources auto-emit `resources/list_changed`). A static `salmon://workers` list resource renders live from the registry; one `salmon://workers/{alias}` resource per connected worker. Add a WebSocket ping loop in the south server that closes (and thereby Releases) a worker that stops answering pings.

**Tech Stack:** Go 1.25, `github.com/modelcontextprotocol/go-sdk/mcp` v1.6.1, `github.com/coder/websocket`. Builds on M1/M2.

---

## File Structure
```
internal/north/resources.go        # worker-context JSON + resource handlers
internal/north/federation.go       # MODIFY: reconcile resources; register list resource
internal/north/federation_test.go  # ADD resource tests
internal/transport/ws/server.go    # MODIFY: heartbeat ping loop -> evict dead workers
```

Resource URIs and payloads:
- `salmon://workers` → `{"workers":[{alias,id,version,tags,max_concurrency,cost_hint,tools:[name]}]}`
- `salmon://workers/{alias}` → `{alias,id,version,tags,max_concurrency,cost_hint,tools:[{name,description}]}`

---

## Task 1: Worker-context rendering

**Files:** Create `internal/north/resources.go`; Test `internal/north/federation_test.go` (add).

- [ ] **Step 1: Failing test** (append to `federation_test.go`)
```go
func TestWorkerContextJSON(t *testing.T) {
	e := registry.Entry{
		Worker: salmonproto.Worker{ID: "id-a", Alias: "a", Version: "1.0.0", Tags: []string{"x"}, MaxConcurrency: 3, CostHint: 2},
		Tools:  []salmonproto.Tool{{Name: "echo", Description: "d"}},
	}
	b := workerContextJSON(e)
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["alias"] != "a" || got["max_concurrency"].(float64) != 3 {
		t.Fatalf("bad context: %s", b)
	}
	tools := got["tools"].([]any)
	if tools[0].(map[string]any)["name"] != "echo" {
		t.Fatalf("bad tools: %s", b)
	}
}
```
Add import `"github.com/salmonprotocol/gateway/internal/registry"` to the test file.

- [ ] **Step 2: Run** `go test ./internal/north/ -run TestWorkerContextJSON -v` → FAIL (undefined).

- [ ] **Step 3: Implement** `internal/north/resources.go`
```go
package north

import (
	"encoding/json"

	"github.com/salmonprotocol/gateway/internal/registry"
)

const (
	workersURI       = "salmon://workers"
	workerURIPrefix  = "salmon://workers/"
)

func workerURI(alias string) string { return workerURIPrefix + alias }

type toolView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type workerView struct {
	Alias          string     `json:"alias"`
	ID             string     `json:"id"`
	Version        string     `json:"version"`
	Tags           []string   `json:"tags"`
	MaxConcurrency int        `json:"max_concurrency"`
	CostHint       float64    `json:"cost_hint"`
	Tools          []toolView `json:"tools"`
}

func viewOf(e registry.Entry) workerView {
	tools := make([]toolView, 0, len(e.Tools))
	for _, t := range e.Tools {
		tools = append(tools, toolView{Name: t.Name, Description: t.Description})
	}
	tags := e.Worker.Tags
	if tags == nil {
		tags = []string{}
	}
	return workerView{
		Alias: e.Worker.Alias, ID: e.Worker.ID, Version: e.Worker.Version,
		Tags: tags, MaxConcurrency: e.Worker.MaxConcurrency, CostHint: e.Worker.CostHint,
		Tools: tools,
	}
}

func workerContextJSON(e registry.Entry) []byte {
	b, _ := json.Marshal(viewOf(e))
	return b
}

func workersListJSON(entries []registry.Entry) []byte {
	views := make([]workerView, 0, len(entries))
	for _, e := range entries {
		views = append(views, viewOf(e))
	}
	b, _ := json.Marshal(map[string]any{"workers": views})
	return b
}
```

- [ ] **Step 4: Run** `go test ./internal/north/ -run TestWorkerContextJSON -v` → PASS.

- [ ] **Step 5: Commit** `git add internal/north/ && git commit -m "feat(north): worker-context JSON rendering for MCP resources"`

---

## Task 2: Federation exposes resources + list_changed

**Files:** Modify `internal/north/federation.go`; Test add.

- [ ] **Step 1: Failing tests** (append to `federation_test.go`)
```go
func TestFederationExposesWorkerResources(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", "echo", false)
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer cs.Close()

	res, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("list resources: %v", err)
	}
	uris := map[string]bool{}
	for _, r := range res.Resources {
		uris[r.URI] = true
	}
	if !uris["salmon://workers"] || !uris["salmon://workers/echo-1"] {
		t.Fatalf("missing resources: %v", uris)
	}

	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "salmon://workers/echo-1"})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if rr.Contents[0].Text == "" || !contains(rr.Contents[0].Text, `"alias":"echo-1"`) {
		t.Fatalf("bad resource body: %s", rr.Contents[0].Text)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func TestFederationResourceListChangedOnJoin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	f := New(gw)
	go f.Run(ctx)
	changed := make(chan struct{}, 4)
	opts := &mcp.ClientOptions{
		ResourceListChangedHandler: func(context.Context, *mcp.ResourceListChangedRequest) { changed <- struct{}{} },
	}
	cs := connectClient(t, ctx, f, opts)
	defer cs.Close()
	time.Sleep(50 * time.Millisecond)
	admitFakeWorker(t, gw, "echo-1", "echo", false)
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("no resources/list_changed after worker joined")
	}
}
```
Add imports `"strings"` to the test file.

- [ ] **Step 2: Run** `go test ./internal/north/ -run "TestFederationExposesWorkerResources|TestFederationResourceListChanged" -v` → FAIL.

- [ ] **Step 3: Implement** — modify `internal/north/federation.go`:

In `New`, after creating the server, register the static list resource and a `currentRes` set:
```go
func New(gw *gateway.Gateway) *Federation {
	f := &Federation{
		gw:         gw,
		server:     mcp.NewServer(&mcp.Implementation{Name: "salmon-gateway", Version: "v0.1.0"}, nil),
		current:    make(map[string]bool),
		currentRes: make(map[string]bool),
	}
	f.server.AddResource(
		&mcp.Resource{URI: workersURI, Name: "workers", Description: "All connected Salmon workers", MIMEType: "application/json"},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			body := workersListJSON(f.gw.Registry().List())
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: workersURI, MIMEType: "application/json", Text: string(body)}}}, nil
		},
	)
	return f
}
```
Add the field to the struct:
```go
	currentRes map[string]bool // set of per-worker resource URIs currently registered
```

In `Reconcile`, after the tool diff, add a resource diff over the same `desired` worker set. Compute desired resource URIs from registry aliases:
```go
	// --- resources (one per worker) ---
	desiredRes := map[string]string{} // uri -> alias
	for _, e := range f.gw.Registry().List() {
		desiredRes[workerURI(e.Worker.Alias)] = e.Worker.Alias
	}
	for uri, alias := range desiredRes {
		if !f.currentRes[uri] {
			f.addWorkerResource(uri, alias)
			f.currentRes[uri] = true
		}
	}
	var removeRes []string
	for uri := range f.currentRes {
		if _, ok := desiredRes[uri]; !ok {
			removeRes = append(removeRes, uri)
			delete(f.currentRes, uri)
		}
	}
	if len(removeRes) > 0 {
		f.server.RemoveResources(removeRes...)
	}
```
(Place this inside `Reconcile` under the existing tool-removal block, still holding `f.mu`.)

Add the resource handler factory:
```go
func (f *Federation) addWorkerResource(uri, alias string) {
	f.server.AddResource(
		&mcp.Resource{URI: uri, Name: alias, Description: "Salmon worker context", MIMEType: "application/json"},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			e, ok := f.gw.Registry().GetByAlias(alias)
			if !ok {
				return nil, mcp.ResourceNotFoundError(uri)
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(workerContextJSON(e))}}}, nil
		},
	)
}
```
> Verify `mcp.ResourceNotFoundError` exists with `go doc github.com/modelcontextprotocol/go-sdk/mcp ResourceNotFoundError`; if the name differs, return a plain `error`.

- [ ] **Step 4: Run** `go test ./internal/north/ -v` → all PASS.

- [ ] **Step 5: Commit** `git add internal/north/ && git commit -m "feat(north): expose worker context as MCP resources with dynamic list_changed"`

---

## Task 3: South heartbeat eviction

**Files:** Modify `internal/transport/ws/server.go`.

- [ ] **Step 1: Implement** — in `handle`, after admission and starting the out-pump goroutine, start a ping loop that evicts a silent worker:
```go
	// Heartbeat: ping the worker; if it stops answering, close (read loop then Releases).
	go func() {
		ticker := time.NewTicker(heartbeatIntervalS * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					_ = c.Close(websocket.StatusPolicyViolation, "heartbeat timeout")
					return
				}
			}
		}
	}()
```
(`heartbeatIntervalS` and `websocket`/`time`/`context` are already imported.)

- [ ] **Step 2: Build + existing tests stay green**

Run: `go build ./... && go test ./internal/transport/ws/ -v`
Expected: PASS (handshake + dispatch tests unaffected; Python `websockets` auto-answers WS pings).

- [ ] **Step 3: Commit** `git add internal/transport/ws/ && git commit -m "feat(ws): heartbeat ping loop evicts unresponsive workers"`

> Heartbeat eviction is timing-based; the cross-language integration test (M1) already proves clean Release on normal disconnect. A dedicated multi-second silent-peer test is intentionally omitted to avoid flakiness.

---

## Task 4: Final green + docs

**Files:** Modify `README.md`.

- [ ] **Step 1:** Update README Roadmap — mark M3 done: `MCP resources (salmon://workers), resources/list_changed, heartbeat eviction`.

- [ ] **Step 2: Run** `make test` → all Go + Python + integration PASS.

- [ ] **Step 3: Commit** `git add -A && git commit -m "docs: M3 complete — context resources + liveness"`

---

## Self-Review Notes

**Spec coverage (§5.3, §5.4, §7):** resources `salmon://workers` + `salmon://workers/{alias}` ✓(T1,T2) · `resources/list_changed` ✓(T2) · heartbeat eviction ✓(T3) · reconnect Release already in M1. `resources/subscribe` per-resource updates: deferred (YAGNI for M3; list_changed covers the dynamic-context requirement).

**Type consistency:** `workerURI(alias)`, `viewOf`, `workerContextJSON`, `workersListJSON` defined T1, used T2. `Federation.currentRes` added T2, used in `Reconcile`/`addWorkerResource`. Resource handler signature `func(ctx, *mcp.ReadResourceRequest)(*mcp.ReadResourceResult, error)` matches SDK.

**Known risk:** `mcp.ResourceNotFoundError` name (T2) — verify via `go doc`; fallback to plain error. Heartbeat test omitted by design (T3 note).
