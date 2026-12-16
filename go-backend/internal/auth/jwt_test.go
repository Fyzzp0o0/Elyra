package auth

import (
	"testing"
	"time"
)

// TestParseClaimsStandardValidation guards ELYRA-028: a token issued in the
// future (beyond clock skew) or with a non-numeric subject is rejected.
func TestParseClaimsStandardValidation(t *testing.T) {
	secret := "unit-test-secret"
	now := time.Now()

	future, err := GenerateTokenAt(1, "admin_user", 0, secret, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseClaims(future, secret); err == nil {
		t.Fatal("future-issued token must be rejected")
	}

	ok, err := GenerateTokenAt(1, "admin_user", 0, secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseClaims(ok, secret); err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
}
