package oauthserver

import (
	"crypto/rand"
	"encoding/hex"
)

// GenerateAuthorizationCode 生成授权码
func GenerateAuthorizationCode() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
