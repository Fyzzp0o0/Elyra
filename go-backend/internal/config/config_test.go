package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTLSDefaultsFromEnv(t *testing.T) {
	for key := range map[string]bool{
		"SERVER_ADDR": true, "SERVER_CERT_FILE": true, "SERVER_KEY_FILE": true,
		"PANEL_DEPLOY_DIR": true, "DB_TYPE": true, "DB_PATH": true,
	} {
		t.Setenv(key, "")
	}
	t.Setenv("SERVER_CERT_FILE", "/x/cert.pem")
	t.Setenv("SERVER_KEY_FILE", "/x/key.pem")
	cfg := FromEnv()
	if cfg.Addr != ":443" {
		t.Fatalf("cert set + no explicit port → want :443, got %q", cfg.Addr)
	}
	if cfg.CertFile != "/x/cert.pem" || cfg.KeyFile != "/x/key.pem" {
		t.Fatalf("cert/key not honored: %+v", cfg)
	}
}

func TestTLSFromDeployDirConvention(t *testing.T) {
	for key := range map[string]bool{
		"SERVER_ADDR": true, "SERVER_CERT_FILE": true, "SERVER_KEY_FILE": true,
		"PANEL_DEPLOY_DIR": true, "DB_TYPE": true, "DB_PATH": true,
	} {
		t.Setenv(key, "")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tls"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls", "cert.pem"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls", "private.key"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANEL_DEPLOY_DIR", dir)
	cfg := FromEnv()
	if cfg.Addr != ":443" || cfg.CertFile != filepath.Join(dir, "tls", "cert.pem") {
		t.Fatalf("auto-discover failed: %+v", cfg)
	}
}

func TestPlainHTTPWithoutCerts(t *testing.T) {
	for key := range map[string]bool{
		"SERVER_ADDR": true, "SERVER_CERT_FILE": true, "SERVER_KEY_FILE": true,
		"PANEL_DEPLOY_DIR": true, "DB_TYPE": true, "DB_PATH": true,
	} {
		t.Setenv(key, "")
	}
	t.Setenv("PANEL_DEPLOY_DIR", t.TempDir())
	cfg := FromEnv()
	if cfg.Addr != ":6365" || cfg.CertFile != "" {
		t.Fatalf("want plain :6365, got %+v", cfg)
	}
}

func TestExplicitPortWinsOverTLSDefault(t *testing.T) {
	for key := range map[string]bool{
		"SERVER_ADDR": true, "SERVER_CERT_FILE": true, "SERVER_KEY_FILE": true,
		"PANEL_DEPLOY_DIR": true, "DB_TYPE": true, "DB_PATH": true,
	} {
		t.Setenv(key, "")
	}
	t.Setenv("SERVER_CERT_FILE", "/x/cert.pem")
	t.Setenv("SERVER_KEY_FILE", "/x/key.pem")
	t.Setenv("SERVER_ADDR", ":8443")
	cfg := FromEnv()
	if cfg.Addr != ":8443" {
		t.Fatalf("explicit port must win, got %q", cfg.Addr)
	}
}
