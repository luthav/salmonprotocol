package gateway

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func newGW() *Gateway {
	return New(auth.NewPubkeyAuthenticator(map[string]string{}))
}

func regPayload(alias string) salmonproto.RegisterPayload {
	return salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-" + alias, Alias: alias, MaxConcurrency: 2},
		Tools:  []salmonproto.Tool{{Name: "echo"}},
	}
}

func TestDispatchUnavailableWorker(t *testing.T) {
	gw := newGW()
	_, err := gw.Dispatch(context.Background(), "ghost", "echo", json.RawMessage(`{}`), nil)
	if err == nil {
		t.Fatal("expected WORKER_UNAVAILABLE error")
	}
}

func TestAdmitThenReleaseRemovesWorker(t *testing.T) {
	gw := newGW()
	out := make(chan salmonproto.Envelope, 4)
	if err := gw.Admit(regPayload("a"), session.New("a", 2, out)); err != nil {
		t.Fatal(err)
	}
	if _, ok := gw.Registry().GetByAlias("a"); !ok {
		t.Fatal("worker not registered after admit")
	}
	gw.Release("a")
	if _, ok := gw.Registry().GetByAlias("a"); ok {
		t.Fatal("worker still present after release")
	}
	if _, err := gw.Dispatch(context.Background(), "a", "echo", json.RawMessage(`{}`), nil); err == nil {
		t.Fatal("expected error dispatching to released worker")
	}
}

func TestAdmitDuplicateAliasFails(t *testing.T) {
	gw := newGW()
	out := make(chan salmonproto.Envelope, 4)
	if err := gw.Admit(regPayload("a"), session.New("a", 2, out)); err != nil {
		t.Fatal(err)
	}
	if err := gw.Admit(regPayload("a"), session.New("a", 2, out)); err == nil {
		t.Fatal("expected ALIAS_TAKEN error on duplicate admit")
	}
}

func TestDispatchTimesOut(t *testing.T) {
	gw := newGW()
	gw.SetTaskTimeout(100 * time.Millisecond)
	out := make(chan salmonproto.Envelope, 8)
	if err := gw.Admit(regPayload("a"), session.New("a", 2, out)); err != nil {
		t.Fatal(err)
	}
	go func() { // drain so the session's sends don't block
		for range out {
		}
	}()
	// Worker never responds -> the per-task timeout should fire.
	_, err := gw.Dispatch(context.Background(), "a", "echo", json.RawMessage(`{}`), nil)
	if err == nil {
		t.Fatal("expected timeout error when worker never responds")
	}
}

func TestUpdateUnknownWorkerFails(t *testing.T) {
	gw := newGW()
	if err := gw.UpdateWorker(regPayload("ghost")); err == nil {
		t.Fatal("expected error updating unknown worker")
	}
}
