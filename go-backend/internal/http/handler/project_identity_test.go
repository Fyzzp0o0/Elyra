package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeWritesElyraVersionOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("JWT_SECRET=keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &systemUpgradeExecutor{}
	for i := 0; i < 2; i++ {
		if err := e.updateEnvVersion(path, "next"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "ELYRA_VERSION=next\n") != 1 {
		t.Fatalf("missing or duplicate ELYRA_VERSION in %q", data)
	}
}

func TestPanelVersionReadsElyra(t *testing.T) {
	t.Setenv("ELYRA_VERSION", "elyra")
	if got := currentPanelVersion(); got != "elyra" {
		t.Fatalf("version = %q", got)
	}
	os.Unsetenv("ELYRA_VERSION")
	if got := currentPanelVersion(); got != "dev" {
		t.Fatalf("version fallback = %q", got)
	}
}
