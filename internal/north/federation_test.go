package north

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/internal/registry"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// admitFakeWorker binds a session whose responder echoes a fixed result and
// optional progress, then admits it to the gateway.
func admitFakeWorker(t *testing.T, gw *gateway.Gateway, alias, tool string, withProgress bool) {
	t.Helper()
	out := make(chan salmonproto.Envelope, 16)
	rp := salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-" + alias, Alias: alias, MaxConcurrency: 4},
		Tools:  []salmonproto.Tool{{Name: tool, Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}},
	}
	sess := session.New(alias, rp.Worker.MaxConcurrency, out)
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
	found := false
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
		if tl.Name == "echo-1__echo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected echo-1__echo in %v", names)
	}
}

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

	gw.Release("echo-1") // session gone; cached MCP tool still routes by alias

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo-1__echo", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call returned transport error, expected IsError result: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected IsError result for unavailable worker")
	}
}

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
	time.Sleep(50 * time.Millisecond) // let the client session finish initializing

	admitFakeWorker(t, gw, "echo-1", "echo", false)

	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("no tools/list_changed notification after worker joined")
	}
}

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
	if !strings.Contains(rr.Contents[0].Text, `"alias":"echo-1"`) {
		t.Fatalf("bad resource body: %s", rr.Contents[0].Text)
	}
}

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

func TestFederationReflectsWorkerUpdate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", "echo", false)
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer cs.Close()

	// Runtime update: echo -> greet.
	if err := gw.UpdateWorker(salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-echo-1", Alias: "echo-1", MaxConcurrency: 4},
		Tools:  []salmonproto.Tool{{Name: "greet", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	f.Reconcile()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	names := map[string]bool{}
	for _, tl := range res.Tools {
		names[tl.Name] = true
	}
	if !names["echo-1__greet"] || names["echo-1__echo"] {
		t.Fatalf("update not reflected (want greet, not echo): %v", names)
	}
}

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
