package auth

// Authenticator verifies a worker's signed challenge. Pluggable; pubkey is the default.
type Authenticator interface {
	// Verify checks that sigB64 is a valid signature of nonce by workerID's key.
	Verify(workerID string, nonce []byte, sigB64 string) (bool, error)
}
