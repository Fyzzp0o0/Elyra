package handler

import (
	"crypto/ed25519"
	"testing"
)

// TestReleaseSigningPublicKeyParses guards the embedded Ed25519 release
// signing key: panel self-upgrade refuses every asset whose signature does
// not verify, so a corrupted PEM must fail the build's test suite.
func TestReleaseSigningPublicKeyParses(t *testing.T) {
	pub := releaseSigningPublicKey()
	if len(pub) != ed25519.PublicKeySize {
		t.Fatalf("embedded release public key has %d bytes, want %d", len(pub), ed25519.PublicKeySize)
	}
}
