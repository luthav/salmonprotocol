package north

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/luthav/salmonprotocol/internal/auth"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMetaToolsAreFixed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	names := map[string]bool{}
	for _, tl := range res.Tools {
		names[tl.Name] = true
	}
	for _, want := range []string{ToolGetWorkers, ToolInvokeWorker, ToolInvokeWorkers} {
		if !names[want] {
			t.Fatalf("missing meta-tool %q in %v", want, names)
		}
	}
}

func TestGetConnectedWorkersIncludesSchema(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", false)
	f := New(gw)
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: ToolGetWorkers, Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	var body struct {
		Count   int `json:"count"`
		Workers []struct {
			Alias string `json:"alias"`
			Tools []struct {
				Name        string         `json:"name"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"workers"`
	}
	if err := json.Unmarshal([]byte(textOf(res)), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, textOf(res))
	}
	if body.Count != 1 || body.Workers[0].Alias != "echo-1" {
		t.Fatalf("bad workers: %+v", body)
	}
	if body.Workers[0].Tools[0].InputSchema["type"] != "object" {
		t.Fatalf("missing tool input schema: %+v", body.Workers[0].Tools)
	}
}

func TestInvokeWorkerRoutes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", false)
	f := New(gw)
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInvokeWorker,
		Arguments: map[string]any{"worker": "echo-1", "tool": "echo", "input": map[string]any{"text": "hi"}},
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %s", textOf(res))
	}
	if textOf(res) != `{"echo":"hi"}` {
		t.Fatalf("bad result: %s", textOf(res))
	}
}

func TestInvokeWorkerBadArgs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	f := New(gw)
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInvokeWorker,
		Arguments: map[string]any{"tool": "echo"}, // missing worker
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected IsError for missing worker")
	}
}

func TestInvokeWorkerRelaysProgress(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", true) // emits progress 0.5
	f := New(gw)

	progresses := make(chan float64, 8)
	opts := &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			progresses <- req.Params.Progress
		},
	}
	cs := connectClient(t, ctx, f, opts)
	defer func() { _ = cs.Close() }()

	_, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInvokeWorker,
		Arguments: map[string]any{"worker": "echo-1", "tool": "echo", "input": map[string]any{"text": "hi"}},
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
		t.Fatal("no progress relayed via invoke_worker")
	}
}

func TestInvokeWorkersFanOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", false)
	admitFakeWorker(t, gw, "echo-2", false)
	f := New(gw)
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolInvokeWorkers,
		Arguments: map[string]any{"calls": []map[string]any{
			{"worker": "echo-1", "tool": "echo", "input": map[string]any{"text": "a"}},
			{"worker": "echo-2", "tool": "echo", "input": map[string]any{"text": "b"}},
			{"worker": "ghost", "tool": "echo", "input": map[string]any{}}, // unavailable
		}},
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	var body struct {
		Results []struct {
			Worker string          `json:"worker"`
			OK     bool            `json:"ok"`
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(textOf(res)), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, textOf(res))
	}
	if len(body.Results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(body.Results))
	}
	if !body.Results[0].OK || string(body.Results[0].Result) != `{"echo":"hi"}` {
		t.Fatalf("call 0 wrong: %+v", body.Results[0])
	}
	if !body.Results[1].OK {
		t.Fatalf("call 1 wrong: %+v", body.Results[1])
	}
	if body.Results[2].OK || body.Results[2].Error == "" {
		t.Fatalf("call 2 (ghost) should have errored: %+v", body.Results[2])
	}
}
