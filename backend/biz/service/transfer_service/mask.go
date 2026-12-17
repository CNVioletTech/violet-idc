package transfer_service

import (
	"strings"
)

// 打码规则：只给对方看得出"是不是我要找的那个人"，看不出完整信息。
//
//	邮箱  user@example.com  → u***@example.com
//	手机  13800138000       → 138****8000
//	其他  alice             → a***e；两个字以内 → a*
func maskIdentifier(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if at := strings.LastIndex(s, "@"); at > 0 {
		local := []rune(s[:at])
		return string(local[0]) + "***" + s[at:]
	}
	if isPhoneLike(s) {
		digits := []rune(s)
		if len(digits) >= 7 {
			return string(digits[:3]) + "****" + string(digits[len(digits)-4:])
		}
	}
	return maskName(s)
}

// maskName 名称打码：保留首尾各一个字。
func maskName(s string) string {
	r := []rune(strings.TrimSpace(s))
	switch {
	case len(r) == 0:
		return ""
	case len(r) <= 2:
		return string(r[0]) + "*"
	default:
		return string(r[0]) + "***" + string(r[len(r)-1])
	}
}

// isPhoneLike 只由数字（可带前导 +）组成，且至少 6 位。
func isPhoneLike(s string) bool {
	s = strings.TrimPrefix(s, "+")
	if len(s) < 6 {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// normalizePhone 去掉空格和连字符（"138 0013-8000" → "13800138000"）。
func normalizePhone(s string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s))
}
