package session

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/google/uuid"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// ErrNoCapacity is returned by Dispatch when the worker is already running
// max_concurrency tasks.
var ErrNoCapacity = errors.New("NO_CAPACITY")

// ProgressFunc receives streamed progress updates for a dispatched task.
type ProgressFunc func(salmonproto.ProgressPayload)

// TaskOutcome is the terminal result of a dispatched task: exactly one of Result/Err.
type TaskOutcome struct {
	Result json.RawMessage
	Err    *salmonproto.TaskErrorPayload
}

type pending struct {
	onProgress ProgressFunc
	done       chan TaskOutcome
}

// Session represents one admitted worker connection. It owns the outbound channel
// and correlates dispatched tasks to their progress/result/error messages.
type Session struct {
	Alias          string
	maxConcurrency int
	out            chan<- salmonproto.Envelope
	mu             sync.Mutex
	tasks          map[string]*pending
}

// New creates a session. maxConcurrency <= 0 means unlimited.
func New(alias string, maxConcurrency int, out chan<- salmonproto.Envelope) *Session {
	return &Session{Alias: alias, maxConcurrency: maxConcurrency, out: out, tasks: make(map[string]*pending)}
}

// Dispatch sends a task to the worker and blocks until a result/error arrives or ctx ends.
func (s *Session) Dispatch(ctx context.Context, tool string, input json.RawMessage, onProgress ProgressFunc) (TaskOutcome, error) {
	taskID := uuid.NewString()
	p := &pending{onProgress: onProgress, done: make(chan TaskOutcome, 1)}
	s.mu.Lock()
	if s.maxConcurrency > 0 && len(s.tasks) >= s.maxConcurrency {
		s.mu.Unlock()
		return TaskOutcome{}, ErrNoCapacity
	}
	s.tasks[taskID] = p
	s.mu.Unlock()

	payload, _ := json.Marshal(salmonproto.DispatchPayload{TaskID: taskID, Tool: tool, Input: input})
	s.out <- salmonproto.Envelope{V: 1, Type: salmonproto.TypeTaskDispatch, ID: uuid.NewString(), Payload: payload}

	select {
	case oc := <-p.done:
		return oc, nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.tasks, taskID)
		s.mu.Unlock()
		// Best-effort: tell the worker to stop working on this task.
		cp, _ := json.Marshal(salmonproto.CancelPayload{TaskID: taskID, Reason: ctx.Err().Error()})
		select {
		case s.out <- salmonproto.Envelope{V: 1, Type: salmonproto.TypeTaskCancel, ID: uuid.NewString(), Payload: cp}:
		default:
		}
		return TaskOutcome{}, ctx.Err()
	}
}

// HandleInbound routes a worker->gateway message to the waiting task.
func (s *Session) HandleInbound(e salmonproto.Envelope) {
	switch e.Type {
	case salmonproto.TypeTaskProgress:
		var pp salmonproto.ProgressPayload
		if json.Unmarshal(e.Payload, &pp) == nil {
			s.mu.Lock()
			p := s.tasks[pp.TaskID]
			s.mu.Unlock()
			if p != nil && p.onProgress != nil {
				p.onProgress(pp)
			}
		}
	case salmonproto.TypeTaskResult:
		var rp salmonproto.ResultPayload
		if json.Unmarshal(e.Payload, &rp) == nil {
			s.finish(rp.TaskID, TaskOutcome{Result: rp.Result})
		}
	case salmonproto.TypeTaskError:
		var ep salmonproto.TaskErrorPayload
		if json.Unmarshal(e.Payload, &ep) == nil {
			s.finish(ep.TaskID, TaskOutcome{Err: &ep})
		}
	}
}

func (s *Session) finish(taskID string, oc TaskOutcome) {
	s.mu.Lock()
	p := s.tasks[taskID]
	delete(s.tasks, taskID)
	s.mu.Unlock()
	if p != nil {
		p.done <- oc
	}
}
