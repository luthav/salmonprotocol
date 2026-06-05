package auth

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func mintToken(t *testing.T, secret []byte, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString(secret)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func TestJWTVerifyAccepts(t *testing.T) {
	secret := []byte("super-secret-value")
	a := NewJWTAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(secret)})
	nonce := []byte("a-challenge-nonce-32-bytes-long!")
	token := mintToken(t, secret, jwt.MapClaims{
		"sub":   "wrk_1",
		"nonce": base64.StdEncoding.EncodeToString(nonce),
		"exp":   time.Now().Add(time.Minute).Unix(),
	})
	ok, err := a.Verify("wrk_1", nonce, token)
	if err != nil || !ok {
		t.Fatalf("expected accept, got ok=%v err=%v", ok, err)
	}
}

func TestJWTVerifyRejectsUnknownWorker(t *testing.T) {
	a := NewJWTAuthenticator(map[string]string{})
	if _, err := a.Verify("ghost", []byte("x"), "tok"); err == nil {
		t.Fatal("expected error for unknown worker")
	}
}

func TestJWTVerifyRejectsWrongNonce(t *testing.T) {
	secret := []byte("super-secret-value")
	a := NewJWTAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(secret)})
	token := mintToken(t, secret, jwt.MapClaims{
		"sub":   "wrk_1",
		"nonce": base64.StdEncoding.EncodeToString([]byte("some-other-nonce")),
		"exp":   time.Now().Add(time.Minute).Unix(),
	})
	ok, _ := a.Verify("wrk_1", []byte("a-challenge-nonce-32-bytes-long!"), token)
	if ok {
		t.Fatal("expected reject for nonce mismatch (replay protection)")
	}
}

func TestJWTVerifyRejectsWrongSecret(t *testing.T) {
	good := []byte("super-secret-value")
	a := NewJWTAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(good)})
	nonce := []byte("a-challenge-nonce-32-bytes-long!")
	token := mintToken(t, []byte("attacker-secret"), jwt.MapClaims{
		"sub":   "wrk_1",
		"nonce": base64.StdEncoding.EncodeToString(nonce),
		"exp":   time.Now().Add(time.Minute).Unix(),
	})
	ok, _ := a.Verify("wrk_1", nonce, token)
	if ok {
		t.Fatal("expected reject for bad signature")
	}
}

func TestJWTVerifyRejectsExpired(t *testing.T) {
	secret := []byte("super-secret-value")
	a := NewJWTAuthenticator(map[string]string{"wrk_1": base64.StdEncoding.EncodeToString(secret)})
	nonce := []byte("a-challenge-nonce-32-bytes-long!")
	token := mintToken(t, secret, jwt.MapClaims{
		"sub":   "wrk_1",
		"nonce": base64.StdEncoding.EncodeToString(nonce),
		"exp":   time.Now().Add(-time.Minute).Unix(),
	})
	ok, _ := a.Verify("wrk_1", nonce, token)
	if ok {
		t.Fatal("expected reject for expired token")
	}
}
