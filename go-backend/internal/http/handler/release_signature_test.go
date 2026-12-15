package handler

import (
	"crypto/ed25519"
	"fmt"
	"net/http"
	"strings"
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

// TestVerifyReleaseChecksumSignatureFailClosed guards the SEC-003 fix: at or
// above the first fully signed release line a missing/unreachable signature
// file must abort the upgrade; below it the legacy skip is preserved.
func TestVerifyReleaseChecksumSignatureFailClosed(t *testing.T) {
	originalGet := systemUpgradeHTTPGet
	defer func() { systemUpgradeHTTPGet = originalGet }()
	systemUpgradeHTTPGet = func(client *http.Client, url string) (*http.Response, error) {
		return nil, fmt.Errorf("network unreachable")
	}

	h := &Handler{}

	t.Run("modern release is refused when signature is missing", func(t *testing.T) {
		err := h.verifyReleaseChecksumSignature("5.12.0", "Elyra-Panel-linux-amd64", []byte("sha256-checksum"))
		if err == nil || !strings.Contains(err.Error(), "发布签名缺失") {
			t.Fatalf("verifyReleaseChecksumSignature() error = %v, want missing-signature refusal", err)
		}
	})

	t.Run("legacy release keeps the documented skip", func(t *testing.T) {
		if err := h.verifyReleaseChecksumSignature("5.8.0", "Elyra-Guardd-linux-amd64", []byte("sha256-checksum")); err != nil {
			t.Fatalf("legacy release must skip a missing signature, got %v", err)
		}
	})
}
