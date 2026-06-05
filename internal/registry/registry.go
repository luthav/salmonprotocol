package registry

import (
	"fmt"
	"sync"

	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

// Entry is the gateway's record of one connected worker.
type Entry struct {
	Worker   salmonproto.Worker
	Tools    []salmonproto.Tool
	InFlight int
}

// Registry holds the dynamic set of admitted workers keyed by alias and notifies
// subscribers on every change (the seam M2/M3 use to emit MCP list_changed).
type Registry struct {
	mu      sync.RWMutex
	byAlias map[string]*Entry
	subs    []chan struct{}
}

func New() *Registry {
	return &Registry{byAlias: make(map[string]*Entry)}
}

func (r *Registry) Add(e Entry) error {
	r.mu.Lock()
	if _, exists := r.byAlias[e.Worker.Alias]; exists {
		r.mu.Unlock()
		return fmt.Errorf("ALIAS_TAKEN: %s", e.Worker.Alias)
	}
	cp := e
	r.byAlias[e.Worker.Alias] = &cp
	r.mu.Unlock()
	r.notify()
	return nil
}

// Update replaces an existing worker's spec/tools (runtime worker.update) and
// notifies subscribers. Returns an error if the alias is not registered.
func (r *Registry) Update(e Entry) error {
	r.mu.Lock()
	if _, exists := r.byAlias[e.Worker.Alias]; !exists {
		r.mu.Unlock()
		return fmt.Errorf("UNKNOWN_WORKER: %s", e.Worker.Alias)
	}
	cp := e
	r.byAlias[e.Worker.Alias] = &cp
	r.mu.Unlock()
	r.notify()
	return nil
}

func (r *Registry) Remove(alias string) {
	r.mu.Lock()
	delete(r.byAlias, alias)
	r.mu.Unlock()
	r.notify()
}

func (r *Registry) GetByAlias(alias string) (Entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.byAlias[alias]
	if !ok {
		return Entry{}, false
	}
	return *e, true
}

// List returns a snapshot of all entries.
func (r *Registry) List() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Entry, 0, len(r.byAlias))
	for _, e := range r.byAlias {
		out = append(out, *e)
	}
	return out
}

// Subscribe returns a channel that receives a signal on every registry change.
func (r *Registry) Subscribe() <-chan struct{} {
	ch := make(chan struct{}, 16)
	r.mu.Lock()
	r.subs = append(r.subs, ch)
	r.mu.Unlock()
	return ch
}

func (r *Registry) notify() {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
