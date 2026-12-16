package handler

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"sync"
)

// releaseSigningPublicKeyPEM is the Ed25519 public key whose private
// counterpart signs every release asset checksum in CI. Panel self-upgrade
// refuses any asset whose signature does not verify against this key.
const releaseSigningPublicKeyPEM = `-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAStTB41TikB91UEQ39HPIVjp7eDddpSiTsLqCYaSt8V4=
-----END PUBLIC KEY-----`

var (
	releasePubKeyOnce sync.Once
	releasePubKey     ed25519.PublicKey
)

func releaseSigningPublicKey() ed25519.PublicKey {
	releasePubKeyOnce.Do(func() {
		block, _ := pem.Decode([]byte(releaseSigningPublicKeyPEM))
		if block == nil {
			return
		}
		pub, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return
		}
		if k, ok := pub.(ed25519.PublicKey); ok {
			releasePubKey = k
		}
	})
	return releasePubKey
}

// firstFullySignedReleaseVersion is the first release line whose every
// upgrade asset ships a .sha256.sig in CI. Signing existed since 4.0.0, and
// the Guardd asset signature upload landed with the 5.9.0 line (commit
// 5dbd1ad). Below this line a missing signature file is treated as legacy;
// at or above it the check is fail-closed: an asset without a downloadable
// signature is refused.
const firstFullySignedReleaseVersion = "5.9.0"

// verifyReleaseChecksumSignature verifies the Ed25519 signature over the
// exact checksum-file bytes for an asset.
func (h *Handler) verifyReleaseChecksumSignature(version, filename string, checksumBody []byte) error {
	sig, err := h.downloadReleaseAsset(version, filename+".sha256.sig")
	if err != nil {
		// 5.9.0 之前的发布签名资产不全(Guardd 无 .sig):仅这些 legacy
		// 版本允许跳过(签名一经存在则必须验证通过,见下方)。
		if compareReleaseVersions(version, firstFullySignedReleaseVersion) < 0 {
			log.Printf("release signature unavailable for %s@%s: %v (legacy release)", filename, version, err)
			return nil
		}
		return fmt.Errorf("%s 发布签名缺失: %v", filename, err)
	}
	if len(sig) == 0 {
		return errors.New("签名文件为空")
	}
	pub := releaseSigningPublicKey()
	if len(pub) == 0 {
		return errors.New("内置发布公钥无效")
	}
	if !ed25519.Verify(pub, checksumBody, sig) {
		return fmt.Errorf("%s 发布物签名验证失败:资产可能被篡改", filename)
	}
	return nil
}
