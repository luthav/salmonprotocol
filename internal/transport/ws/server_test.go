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
	defer func() { _ = c.Close(websocket.StatusNormalClosure, "") }()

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
