package config

import "testing"

func TestIdentityEnv(t *testing.T) {
	t.Setenv("ELYRA_WEBAUTHN_ORIGIN", "https://new.example")
	if got := IdentityEnv("ELYRA_WEBAUTHN_ORIGIN"); got != "https://new.example" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("ELYRA_WEBAUTHN_ORIGIN", "")
	if got := IdentityEnv("ELYRA_WEBAUTHN_ORIGIN"); got != "" {
		t.Fatalf("got %q", got)
	}
}
