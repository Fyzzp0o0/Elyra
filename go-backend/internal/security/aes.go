package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

type AESCrypto struct {
	key []byte
	// legacyKey 修复(CROSS-025):HKDF 迁移兼容窗口——解密时新旧双试。
	legacyKey []byte
}

func NewAESCrypto(secret string) (*AESCrypto, error) {
	if secret == "" {
		return nil, fmt.Errorf("secret is empty")
	}
	// 修复(CROSS-025):密钥派生由裸 SHA256 升级为 HKDF-SHA256
	// (salt="elyrax"),低熵/弱密钥注入面收窄;加密只写新密钥。
	legacy := sha256.Sum256([]byte(secret))
	return &AESCrypto{key: deriveKeyHKDF(secret, "elyra-aes-v2"), legacyKey: legacy[:]}, nil
}

// deriveKeyHKDF 实现 HKDF-SHA256(无外部依赖):PRK = HMAC(salt, secret),
// OKM = T1 迭代至 32 字节。
func deriveKeyHKDF(secret, info string) []byte {
	salt := []byte("elyrax")
	prk := hmac.New(sha256.New, salt)
	_, _ = prk.Write([]byte(secret))
	key := prk.Sum(nil)

	var okm []byte
	var t []byte
	for i := byte(1); len(okm) < 32; i++ {
		h := hmac.New(sha256.New, key)
		_, _ = h.Write(t)
		_, _ = h.Write([]byte(info))
		_, _ = h.Write([]byte{i})
		t = h.Sum(nil)
		okm = append(okm, t...)
	}
	return okm[:32]
}

// NewAESWireCrypto 修复(CROSS-025 兼容回退):线上信道(命令/探测)加密
// 必须兼容存量 agent(5.17.x 仅 SHA256 解密)——加密用 legacy 密钥,
// 解密双试(legacy 优先,再 HKDF),两端任意版本互解。
// 离线数据(备份/Gist)仍用 NewAESCrypto(HKDF 加密)。
func NewAESWireCrypto(secret string) (*AESCrypto, error) {
	if secret == "" {
		return nil, fmt.Errorf("secret is empty")
	}
	legacy := sha256.Sum256([]byte(secret))
	return &AESCrypto{key: legacy[:], legacyKey: deriveKeyHKDF(secret, "elyra-aes-v2")}, nil
}

func (a *AESCrypto) Encrypt(plain []byte) (string, error) {
	if len(plain) == 0 {
		return "", fmt.Errorf("empty plaintext")
	}
	block, err := aes.NewCipher(a.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, nonce, plain, nil)
	data := append(nonce, sealed...)
	return base64.StdEncoding.EncodeToString(data), nil
}

func (a *AESCrypto) Decrypt(cipherText string) ([]byte, error) {
	plain, err := a.decryptWithKey(cipherText, a.key)
	if err == nil {
		return plain, nil
	}
	// 修复(CROSS-025):HKDF 前持久化的旧密文用 legacy 密钥兜底解。
	if a.legacyKey != nil {
		return a.decryptWithKey(cipherText, a.legacyKey)
	}
	return nil, err
}

func (a *AESCrypto) decryptWithKey(cipherText string, key []byte) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce := raw[:nonceSize]
	data := raw[nonceSize:]
	return gcm.Open(nil, nonce, data, nil)
}
