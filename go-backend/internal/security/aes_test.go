package security

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

// TestAESHKDFCompat guards CROSS-025:新派生(HKDF)加密往返正常,且
// 旧派生(SHA256)持久化的密文仍可解密(双试解窗口)。
func TestAESHKDFCompat(t *testing.T) {
	c, err := NewAESCrypto("my-secret")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := c.Encrypt([]byte("hello elyra"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := c.Decrypt(enc)
	if err != nil || string(plain) != "hello elyra" {
		t.Fatalf("roundtrip = %q err=%v", plain, err)
	}

	// 用旧派生密钥构造 legacy 密文(等价于迁移前的持久化数据)。
	legacy := sha256.Sum256([]byte("my-secret"))
	legacyCrypto := &AESCrypto{key: legacy[:]}
	legacyEnc, err := legacyCrypto.Encrypt([]byte("legacy blob"))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := c.Decrypt(legacyEnc)
	if err != nil || string(decoded) != "legacy blob" {
		t.Fatalf("legacy decrypt = %q err=%v", decoded, err)
	}

	// 新密钥不应等于裸 SHA256(派生确实变更)。
	if base64.StdEncoding.EncodeToString(c.key) == base64.StdEncoding.EncodeToString(legacy[:]) {
		t.Fatal("HKDF key must differ from legacy SHA256 key")
	}
}
