package ws

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/luthav/salmonprotocol/internal/session"
	"github.com/luthav/salmonprotocol/pkg/salmonproto"
)

const (
	heartbeatIntervalS = 20
	protoVersion       = 1
	maxMessageBytes    = 4 << 20 // 4 MiB: room for sizeable tool inputs/results
)

func supportsProtoV1(versions []int) bool {
	for _, v := range versions {
		if v == protoVersion {
			return true
		}
	}
	return false
}

// Server is the south-facing WebSocket endpoint workers connect to.
type Server struct {
	gw      *gateway.Gateway
	maxConn int
	active  atomic.Int64
}

func NewServer(gw *gateway.Gateway) *Server { return &Server{gw: gw} }

// SetMaxConns caps concurrent worker connections (0 = unlimited).
func (s *Server) SetMaxConns(n int) { s.maxConn = n }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.maxConn > 0 {
		if s.active.Add(1) > int64(s.maxConn) {
			s.active.Add(-1)
			http.Error(w, "too many worker connections", http.StatusServiceUnavailable)
			return
		}
		defer s.active.Add(-1)
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"salmon.v1"}})
	if err != nil {
		return
	}
	c.SetReadLimit(maxMessageBytes)
	defer func() { _ = c.Close(websocket.StatusInternalError, "closing") }()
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

	if !supportsProtoV1(hp.ProtoVersions) {
		_ = s.write(ctx, c, salmonproto.TypeConnReject, salmonproto.RejectPayload{Code: "VERSION_UNSUPPORTED", Reason: "gateway speaks salmon proto v1"})
		return
	}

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
	sess := session.New(rp.Worker.Alias, rp.Worker.MaxConcurrency, out)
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

	// Heartbeat: ping the worker; if it stops answering, close. The read loop
	// below then returns and the deferred Release evicts the worker.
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

	for {
		env, err := s.read(ctx, c)
		if err != nil {
			return
		}
		switch env.Type {
		case salmonproto.TypeSysPing:
			_ = s.write(ctx, c, salmonproto.TypeSysPong, struct{}{})
		case salmonproto.TypeWorkerUpdate:
			var up salmonproto.RegisterPayload
			if json.Unmarshal(env.Payload, &up) == nil {
				up.Worker.Alias = rp.Worker.Alias // alias is fixed for the session
				_ = s.gw.UpdateWorker(up)
			}
		default:
			sess.HandleInbound(env)
		}
	}
}
