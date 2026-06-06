package auth

import "sync"

// Reloadable wraps an Authenticator behind a swappable pointer so the credential
// source (e.g. allowlist file) can be reloaded at runtime (SIGHUP) without
// dropping connections.
type Reloadable struct {
	mu    sync.RWMutex
	inner Authenticator
}

func NewReloadable(initial Authenticator) *Reloadable {
	return &Reloadable{inner: initial}
}

func (r *Reloadable) Verify(workerID string, nonce []byte, sigB64 string) (bool, error) {
	r.mu.RLock()
	a := r.inner
	r.mu.RUnlock()
	return a.Verify(workerID, nonce, sigB64)
}

// Set atomically replaces the underlying authenticator.
func (r *Reloadable) Set(a Authenticator) {
	r.mu.Lock()
	r.inner = a
	r.mu.Unlock()
}
