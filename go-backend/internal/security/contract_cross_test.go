package security

import (
	"testing"
)

// TestDecryptAgentProducedCiphertext is the panel half of the CROSS-021
// cross-implementation envelope contract: a ciphertext produced by the
// agent's github.com/go-gost/x/internal/util/crypto implementation must
// decrypt here (AES-256-GCM, key=SHA256(secret), 12B nonce prefix,
// base64 std). Fixture generated 2026-12-16 by the agent test
// internal/util/crypto.TestAgentFixtureForPanelContract.
func TestDecryptAgentProducedCiphertext(t *testing.T) {
	const fixture = "8KzEvsliGMXzAUfwSz4FhvwgRgykKat/vTNif452U5h6GDcQXZdHkciS37jOHqzDpawl5MxzMwIxSQqyRfB47Q=="
	c, err := NewAESCrypto("cross-contract-secret")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := c.Decrypt(fixture)
	if err != nil {
		t.Fatalf("panel cannot decrypt agent-produced envelope: %v", err)
	}
	if string(plain) != `{"contract":"elyra-envelope","n":42}` {
		t.Fatalf("plain = %q", plain)
	}
}
