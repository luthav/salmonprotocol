package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/registry"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// Gateway wires auth + registry + live sessions. It contains no business logic;
// it admits workers and routes dispatches by alias.
type Gateway struct {
	auth        auth.Authenticator
	reg         *registry.Registry
	taskTimeout time.Duration
	mu          sync.RWMutex
	sessions    map[string]*session.Session // alias -> session
}

func New(a auth.Authenticator) *Gateway {
	return &Gateway{auth: a, reg: registry.New(), sessions: make(map[string]*session.Session)}
}

// SetTaskTimeout sets a default per-task deadline applied in Dispatch when the
// caller's context has no earlier deadline. Zero (default) disables it.
func (g *Gateway) SetTaskTimeout(d time.Duration) { g.taskTimeout = d }

func (g *Gateway) Auth() auth.Authenticator     { return g.auth }
func (g *Gateway) Registry() *registry.Registry { return g.reg }

// Admit records a worker's context in the registry and binds its live session.
func (g *Gateway) Admit(rp salmonproto.RegisterPayload, s *session.Session) error {
	if err := g.reg.Add(registry.Entry{Worker: rp.Worker, Tools: rp.Tools}); err != nil {
		return err
	}
	g.mu.Lock()
	g.sessions[rp.Worker.Alias] = s
	g.mu.Unlock()
	return nil
}

// UpdateWorker applies a runtime worker.update (new spec/tools) to the registry.
func (g *Gateway) UpdateWorker(rp salmonproto.RegisterPayload) error {
	return g.reg.Update(registry.Entry{Worker: rp.Worker, Tools: rp.Tools})
}

// Release removes a worker on disconnect.
func (g *Gateway) Release(alias string) {
	g.mu.Lock()
	delete(g.sessions, alias)
	g.mu.Unlock()
	g.reg.Remove(alias)
}

// Dispatch is the seam M2's MCP server calls. Routes by alias to the worker session.
func (g *Gateway) Dispatch(ctx context.Context, alias, tool string, input json.RawMessage, onProgress session.ProgressFunc) (session.TaskOutcome, error) {
	g.mu.RLock()
	s, ok := g.sessions[alias]
	g.mu.RUnlock()
	if !ok {
		return session.TaskOutcome{}, fmt.Errorf("WORKER_UNAVAILABLE: %s", alias)
	}
	if g.taskTimeout > 0 {
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, g.taskTimeout)
			defer cancel()
		}
	}
	return s.Dispatch(ctx, tool, input, onProgress)
}
