package oauthserver

import (
	"crypto/sha256"
	"encoding/base64"
)

const (
	CodeChallengeMethodS256 = "S256"
)

// VerifyPKCE 验证 PKCE code_verifier 是否匹配 code_challenge
func VerifyPKCE(codeVerifier, codeChallenge, method string) bool {
	if method != CodeChallengeMethodS256 {
		return false
	}
	h := sha256.Sum256([]byte(codeVerifier))
	computed := base64.RawURLEncoding.EncodeToString(h[:])
	return computed == codeChallenge
}

// ValidCodeChallengeMethod 检查 code_challenge_method 是否有效
func ValidCodeChallengeMethod(method string) bool {
	return method == CodeChallengeMethodS256
}
