package handler

import (
	"os"
	"testing"
)

// TestAgentVersionGate guards CROSS-007:目标 Agent 版本高于当前面板
// 兼容线时拒绝;dev 面板与满足线放行。
func TestAgentVersionGate(t *testing.T) {
	old := os.Getenv("ELYRA_VERSION")
	defer func() {
		if old == "" {
			_ = os.Unsetenv("ELYRA_VERSION")
		} else {
			_ = os.Setenv("ELYRA_VERSION", old)
		}
	}()

	_ = os.Setenv("ELYRA_VERSION", "5.12.25")
	if err := ensureAgentVersionSupportedByPanel("5.17.0"); err != nil {
		t.Fatalf("5.17.0 must be allowed on 5.12.25: %v", err)
	}
	if err := ensureAgentVersionSupportedByPanel("5.12.2"); err != nil {
		t.Fatalf("5.12.2 must be allowed on 5.12.25: %v", err)
	}

	_ = os.Setenv("ELYRA_VERSION", "5.12.24")
	if err := ensureAgentVersionSupportedByPanel("5.17.0"); err == nil {
		t.Fatal("5.17.0 must be rejected on 5.12.24 (needs ≥5.12.25)")
	}
	if err := ensureAgentVersionSupportedByPanel("5.13.11"); err != nil {
		t.Fatalf("5.13.11 must be allowed on 5.12.24 (needs ≥5.12.21): %v", err)
	}

	_ = os.Unsetenv("ELYRA_VERSION")
	if err := ensureAgentVersionSupportedByPanel("9.9.9"); err != nil {
		t.Fatalf("dev panel must allow any target: %v", err)
	}
}
