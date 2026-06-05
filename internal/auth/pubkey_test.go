package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func TestPubkeyVerifyAccepts(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	a := NewPubkeyAuthenticator(map[string]string{"wrk_1": pubB64})

	nonce := []byte("a-random-nonce-value-32-bytes!!")
	sig := ed25519.Sign(priv, nonce)
	ok, err := a.Verify("wrk_1", nonce, base64.StdEncoding.EncodeToString(sig))
	if err != nil || !ok {
		t.Fatalf("expected accept, got ok=%v err=%v", ok, err)
	}
}

func TestPubkeyVerifyRejectsUnknownWorker(t *testing.T) {
	a := NewPubkeyAuthenticator(map[string]string{})
	_, err := a.Verify("ghost", []byte("x"), "")
	if err == nil {
		t.Fatal("expected error for unknown worker")
	}
}

func TestPubkeyVerifyRejectsBadSignature(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	a := NewPubkeyAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(pub)})
	ok, _ := a.Verify("wrk_1", []byte("nonce"), base64.StdEncoding.EncodeToString([]byte("bad-sig")))
	if ok {
		t.Fatal("expected reject for bad signature")
	}
}
