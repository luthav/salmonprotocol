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
	"github.com/luthav/salmonprotocol/internal/auth"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/luthav/salmonprotocol/pkg/salmonproto"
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
	defer func() { _ = c.Close(websocket.StatusNormalClosure, "") }()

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
