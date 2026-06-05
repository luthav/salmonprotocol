package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
)

// JWTAuthenticator is an alternative (pluggable) Authenticator: instead of signing
// the challenge nonce directly, the worker presents an HS256 JWT whose `nonce` claim
// is bound to the challenge (replay protection) and whose `sub` is its worker id.
// The "signature" field of conn.auth carries the JWT string.
type JWTAuthenticator struct {
	secrets map[string][]byte // worker_id -> HMAC secret
}

func NewJWTAuthenticator(secretsB64 map[string]string) *JWTAuthenticator {
	m := make(map[string][]byte, len(secretsB64))
	for id, b64 := range secretsB64 {
		if raw, err := base64.StdEncoding.DecodeString(b64); err == nil {
			m[id] = raw
		}
	}
	return &JWTAuthenticator{secrets: m}
}

func (a *JWTAuthenticator) Verify(workerID string, nonce []byte, token string) (bool, error) {
	secret, ok := a.secrets[workerID]
	if !ok {
		return false, fmt.Errorf("unknown worker: %s", workerID)
	}

	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		return false, nil // invalid/expired/wrong-secret token: rejected, not a server error
	}

	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return false, nil
	}
	if sub, _ := claims["sub"].(string); sub != workerID {
		return false, nil
	}
	want := base64.StdEncoding.EncodeToString(nonce)
	got, _ := claims["nonce"].(string)
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return false, nil
	}
	return true, nil
}
