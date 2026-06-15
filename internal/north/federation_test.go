package north

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/luthav/salmonprotocol/internal/auth"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/luthav/salmonprotocol/internal/registry"
	"github.com/luthav/salmonprotocol/internal/session"
	"github.com/luthav/salmonprotocol/pkg/salmonproto"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// admitFakeWorker binds a session whose responder echoes a fixed result and
// optional progress, then admits it to the gateway.
func admitFakeWorker(t *testing.T, gw *gateway.Gateway, alias string, withProgress bool) {
	t.Helper()
	out := make(chan salmonproto.Envelope, 16)
	rp := salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-" + alias, Alias: alias, MaxConcurrency: 4},
		Tools:  []salmonproto.Tool{{Name: "echo", Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}},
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
	admitFakeWorker(t, gw, "echo-1", false)
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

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
	defer func() { _ = cs.Close() }()
	time.Sleep(50 * time.Millisecond)
	admitFakeWorker(t, gw, "echo-1", false)
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("no resources/list_changed after worker joined")
	}
}

func TestWorkerUpdateReflectedInResource(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	admitFakeWorker(t, gw, "echo-1", false)
	f := New(gw)
	f.Reconcile()
	cs := connectClient(t, ctx, f, nil)
	defer func() { _ = cs.Close() }()

	if err := gw.UpdateWorker(salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-echo-1", Alias: "echo-1", MaxConcurrency: 4},
		Tools:  []salmonproto.Tool{{Name: "greet", Description: "g", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	}); err != nil {
		t.Fatalf("update: %v", err)
	}

	// Per-worker resource renders live from the registry, so it reflects the update.
	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "salmon://workers/echo-1"})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	body := rr.Contents[0].Text
	if !strings.Contains(body, `"name":"greet"`) || strings.Contains(body, `"name":"echo"`) {
		t.Fatalf("update not reflected (want greet, not echo): %s", body)
	}
}
