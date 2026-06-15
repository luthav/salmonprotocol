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

func TestHandshakeRejectsBadSignature(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(pub)}))
	srv := httptest.NewServer(NewServer(gw))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{Subprotocols: []string{"salmon.v1"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.Close(websocket.StatusNormalClosure, "") }()
	read := func() salmonproto.Envelope { _, d, _ := c.Read(ctx); e, _ := salmonproto.Decode(d); return e }

	writeEnv(ctx, c, salmonproto.TypeConnHello, salmonproto.HelloPayload{WorkerID: "wrk_1", Alias: "a", Pubkey: base64.StdEncoding.EncodeToString(pub), ProtoVersions: []int{1}})
	if read().Type != salmonproto.TypeConnChallenge {
		t.Fatal("expected challenge")
	}
	writeEnv(ctx, c, salmonproto.TypeConnAuth, salmonproto.AuthPayload{Signature: base64.StdEncoding.EncodeToString([]byte("not-a-real-signature"))})
	if rej := read(); rej.Type != salmonproto.TypeConnReject {
		t.Fatalf("expected conn.reject, got %s", rej.Type)
	}
}

func TestHandshakeRejectsUnsupportedVersion(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(pub)}))
	srv := httptest.NewServer(NewServer(gw))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{Subprotocols: []string{"salmon.v1"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.Close(websocket.StatusNormalClosure, "") }()
	read := func() salmonproto.Envelope { _, d, _ := c.Read(ctx); e, _ := salmonproto.Decode(d); return e }

	writeEnv(ctx, c, salmonproto.TypeConnHello, salmonproto.HelloPayload{WorkerID: "wrk_1", Alias: "a", Pubkey: base64.StdEncoding.EncodeToString(pub), ProtoVersions: []int{2}})
	rej := read()
	if rej.Type != salmonproto.TypeConnReject {
		t.Fatalf("expected conn.reject for unsupported version, got %s", rej.Type)
	}
}

func TestWorkerUpdateRefreshesRegistry(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(pub)}))
	srv := httptest.NewServer(NewServer(gw))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c := admitWorker(t, ctx, srv.URL, pub, priv) // admits alias sum-1 with tool "summarize"
	defer func() { _ = c.Close(websocket.StatusNormalClosure, "") }()

	writeEnv(ctx, c, salmonproto.TypeWorkerUpdate, salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "wrk_1", Alias: "sum-1", MaxConcurrency: 2},
		Tools:  []salmonproto.Tool{{Name: "greet", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if e, ok := gw.Registry().GetByAlias("sum-1"); ok && len(e.Tools) == 1 && e.Tools[0].Name == "greet" {
			return // success
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("registry did not reflect worker.update within deadline")
}
