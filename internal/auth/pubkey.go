package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
)

// PubkeyAuthenticator verifies ed25519 challenge signatures against a static allowlist
// mapping worker_id -> base64 public key.
type PubkeyAuthenticator struct {
	allowlist map[string]ed25519.PublicKey
}

func NewPubkeyAuthenticator(allowlistB64 map[string]string) *PubkeyAuthenticator {
	m := make(map[string]ed25519.PublicKey, len(allowlistB64))
	for id, b64 := range allowlistB64 {
		if raw, err := base64.StdEncoding.DecodeString(b64); err == nil && len(raw) == ed25519.PublicKeySize {
			m[id] = ed25519.PublicKey(raw)
		}
	}
	return &PubkeyAuthenticator{allowlist: m}
}

func (a *PubkeyAuthenticator) Verify(workerID string, nonce []byte, sigB64 string) (bool, error) {
	pub, ok := a.allowlist[workerID]
	if !ok {
		return false, fmt.Errorf("unknown worker: %s", workerID)
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return false, fmt.Errorf("bad signature encoding: %w", err)
	}
	return ed25519.Verify(pub, nonce, sig), nil
}
