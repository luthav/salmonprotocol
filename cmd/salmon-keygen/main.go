// Command salmon-keygen generates ed25519 worker keypairs.
//
// Without flags it prints two lines to stdout: the base64 seed, then the base64
// public key. With -workers and -dir it provisions per-worker seed files and a
// gateway allowlist.json (idempotent) — used by the Docker dev entrypoint.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	workers := flag.String("workers", "", "space-separated worker ids to provision")
	dir := flag.String("dir", "/keys", "directory for per-worker seeds + allowlist.json")
	flag.Parse()

	if *workers == "" {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			fail(err)
		}
		pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
		fmt.Println(base64.StdEncoding.EncodeToString(seed))
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		return
	}

	if err := os.MkdirAll(*dir, 0o700); err != nil {
		fail(err)
	}
	allow := map[string]string{}
	for _, id := range strings.Fields(*workers) {
		seedPath := filepath.Join(*dir, id+".seed")
		seed, err := os.ReadFile(seedPath)
		if err != nil {
			raw := make([]byte, ed25519.SeedSize)
			if _, err := rand.Read(raw); err != nil {
				fail(err)
			}
			seed = []byte(base64.StdEncoding.EncodeToString(raw))
			if err := os.WriteFile(seedPath, seed, 0o600); err != nil {
				fail(err)
			}
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(seed)))
		if err != nil || len(raw) != ed25519.SeedSize {
			fail(fmt.Errorf("bad seed for %s", id))
		}
		pub := ed25519.NewKeyFromSeed(raw).Public().(ed25519.PublicKey)
		allow[id] = base64.StdEncoding.EncodeToString(pub)
	}
	out, _ := json.MarshalIndent(allow, "", "  ")
	if err := os.WriteFile(filepath.Join(*dir, "allowlist.json"), out, 0o600); err != nil {
		fail(err)
	}
	fmt.Fprintf(os.Stderr, "provisioned %d worker(s) into %s\n", len(allow), *dir)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "salmon-keygen:", err)
	os.Exit(1)
}
