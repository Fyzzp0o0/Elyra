package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

const (
	algorithm  = "HmacSHA256"
	expireTime = 7 * 24 * time.Hour
)

type Claims struct {
	Sub    string `json:"sub"`
	Iat    int64  `json:"iat"`
	IatMs  int64  `json:"iat_ms"`
	Exp    int64  `json:"exp"`
	User   string `json:"user"`
	Name   string `json:"name"`
	RoleID int    `json:"role_id"`
	// DefaultPasswordPending marks a token issued while the seeded admin
	// still used the well-known default password; the JWT middleware blocks
	// every business API until the password is changed (SEC-001 fix). It is
	// signed as part of the payload, so clients cannot clear it.
	DefaultPasswordPending bool `json:"dpc,omitempty"`
}

type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

func GenerateTokenAt(userID int64, username string, roleID int, secret string, now time.Time) (string, error) {
	return GenerateTokenWithFlags(userID, username, roleID, secret, now, false)
}

// GenerateTokenWithFlags issues a token with the default-password-pending
// flag set according to defaultPasswordPending.
func GenerateTokenWithFlags(userID int64, username string, roleID int, secret string, now time.Time, defaultPasswordPending bool) (string, error) {
	header := tokenHeader{Alg: algorithm, Typ: "JWT"}
	claims := Claims{
		Sub:                    strconv.FormatInt(userID, 10),
		Iat:                    now.Unix(),
		IatMs:                  now.UnixMilli(),
		Exp:                    now.Add(expireTime).Unix(),
		User:                   username,
		DefaultPasswordPending: defaultPasswordPending,
		Name:                   username,
		RoleID:                 roleID,
	}

	headerPart, err := encodeJSON(header)
	if err != nil {
		return "", err
	}
	payloadPart, err := encodeJSON(claims)
	if err != nil {
		return "", err
	}
	sig := sign(headerPart+"."+payloadPart, secret)

	return headerPart + "." + payloadPart + "." + sig, nil
}

func ValidateToken(token, secret string) (Claims, bool) {
	claims, err := ParseClaims(token, secret)
	if err != nil {
		return Claims{}, false
	}
	return claims, true
}

func ParseClaims(token, secret string) (Claims, error) {
	parts := splitToken(token)
	if len(parts) != 3 {
		return Claims{}, errors.New("invalid token")
	}

	signedContent := parts[0] + "." + parts[1]
	expected := sign(signedContent, secret)
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return Claims{}, errors.New("invalid signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, err
	}

	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, err
	}

	if claims.Exp <= time.Now().Unix() {
		return Claims{}, errors.New("token expired")
	}
	// 修复(ELYRA-028):补标准声明校验的缺口——iat 不允许超前当前时间
	// 超过 60s(时钟回拨容差),Sub 必须为可解析的数字用户 ID(中间件已
	// 校验,此处提前拒绝)。nbf/aud/iss 不适用于本闭源 HMAC 体系。
	if claims.Iat > time.Now().Unix()+60 {
		return Claims{}, errors.New("token issued in the future")
	}
	if _, err := strconv.ParseInt(claims.Sub, 10, 64); err != nil {
		return Claims{}, errors.New("invalid token subject")
	}

	return claims, nil
}

func splitToken(token string) []string {
	parts := make([]string, 0, 3)
	current := ""
	for i := 0; i < len(token); i++ {
		if token[i] == '.' {
			parts = append(parts, current)
			current = ""
			continue
		}
		current += string(token[i])
	}
	parts = append(parts, current)
	return parts
}

func encodeJSON(v interface{}) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func sign(content, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(content))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
