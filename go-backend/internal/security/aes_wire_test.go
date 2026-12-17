package security

import (
	"crypto/sha256"
	"testing"
)

// TestAESWireCompat guards CROSS-025 兼容回退:线上信道加密用 legacy
// SHA256 密钥(存量 5.17.x agent 仅此可解),解密双试 HKDF。
func TestAESWireCompat(t *testing.T) {
	w, err := NewAESWireCrypto("node-secret-1")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := w.Encrypt([]byte(`{"type":"UpgradeAgent"}`))
	if err != nil {
		t.Fatal(err)
	}

	// 存量 agent 视角:纯 SHA256 密钥必须能解。
	legacy := sha256.Sum256([]byte("node-secret-1"))
	legacyCrypto := &AESCrypto{key: legacy[:]}
	plain, err := legacyCrypto.Decrypt(enc)
	if err != nil || string(plain) != `{"type":"UpgradeAgent"}` {
		t.Fatalf("legacy agent must decrypt wire ciphertext: %q err=%v", plain, err)
	}

	// 新 agent 视角:NewAESCrypto(HKDF 优先,legacy 兜底)也能解。
	hkdfCrypto, _ := NewAESCrypto("node-secret-1")
	if plain, err := hkdfCrypto.Decrypt(enc); err != nil || string(plain) != `{"type":"UpgradeAgent"}` {
		t.Fatalf("hkdf agent must decrypt wire ciphertext: %q err=%v", plain, err)
	}
}
