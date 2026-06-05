package session

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func TestDispatchReceivesResult(t *testing.T) {
	out := make(chan salmonproto.Envelope, 4)
	s := New("sum-1", 0, out)

	resultCh := make(chan TaskOutcome, 1)
	go func() {
		oc, _ := s.Dispatch(context.Background(), "summarize", json.RawMessage(`{"text":"hi"}`), nil)
		resultCh <- oc
	}()

	disp := <-out
	if disp.Type != salmonproto.TypeTaskDispatch {
		t.Fatalf("expected dispatch, got %s", disp.Type)
	}
	var dp salmonproto.DispatchPayload
	_ = json.Unmarshal(disp.Payload, &dp)

	res, _ := json.Marshal(salmonproto.ResultPayload{TaskID: dp.TaskID, Result: json.RawMessage(`{"ok":true}`)})
	s.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskResult, Payload: res})

	select {
	case oc := <-resultCh:
		if oc.Err != nil {
			t.Fatalf("unexpected err: %v", oc.Err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatch did not return")
	}
}

func TestDispatchRejectsAtCapacity(t *testing.T) {
	out := make(chan salmonproto.Envelope, 4)
	s := New("sum-1", 1, out) // capacity of 1

	// First dispatch occupies the only slot and never resolves.
	go func() { _, _ = s.Dispatch(context.Background(), "t", json.RawMessage(`{}`), nil) }()
	<-out // guarantees the first task is registered (send happens after registration)

	_, err := s.Dispatch(context.Background(), "t", json.RawMessage(`{}`), nil)
	if !errors.Is(err, ErrNoCapacity) {
		t.Fatalf("expected ErrNoCapacity, got %v", err)
	}
}

func TestDispatchCancelNotifiesWorker(t *testing.T) {
	out := make(chan salmonproto.Envelope, 8)
	s := New("a", 0, out)
	ctx, cancel := context.WithCancel(context.Background())

	go func() { _, _ = s.Dispatch(ctx, "t", json.RawMessage(`{}`), nil) }()

	disp := <-out // the task.dispatch
	if disp.Type != salmonproto.TypeTaskDispatch {
		t.Fatalf("expected dispatch, got %s", disp.Type)
	}
	cancel() // caller cancels (timeout/cancel) before the worker responds

	select {
	case env := <-out:
		if env.Type != salmonproto.TypeTaskCancel {
			t.Fatalf("expected task.cancel, got %s", env.Type)
		}
		var cp salmonproto.CancelPayload
		_ = json.Unmarshal(env.Payload, &cp)
		var dp salmonproto.DispatchPayload
		_ = json.Unmarshal(disp.Payload, &dp)
		if cp.TaskID != dp.TaskID {
			t.Fatalf("cancel task_id %q != dispatch task_id %q", cp.TaskID, dp.TaskID)
		}
	case <-time.After(time.Second):
		t.Fatal("no task.cancel sent to worker on context cancellation")
	}
}

func TestDispatchStreamsProgress(t *testing.T) {
	out := make(chan salmonproto.Envelope, 4)
	s := New("sum-1", 0, out)
	seen := make(chan float64, 4)
	go func() {
		_, _ = s.Dispatch(context.Background(), "summarize",
			json.RawMessage(`{}`), func(p salmonproto.ProgressPayload) { seen <- p.Progress })
	}()
	disp := <-out
	var dp salmonproto.DispatchPayload
	_ = json.Unmarshal(disp.Payload, &dp)

	prog, _ := json.Marshal(salmonproto.ProgressPayload{TaskID: dp.TaskID, Progress: 0.5})
	s.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskProgress, Payload: prog})
	res, _ := json.Marshal(salmonproto.ResultPayload{TaskID: dp.TaskID, Result: json.RawMessage(`{}`)})
	s.HandleInbound(salmonproto.Envelope{Type: salmonproto.TypeTaskResult, Payload: res})

	select {
	case got := <-seen:
		if got != 0.5 {
			t.Fatalf("expected progress 0.5, got %v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no progress received")
	}
}
