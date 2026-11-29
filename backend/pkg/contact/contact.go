// Package contact 邮箱 / 手机号的格式校验与归一化（登录、注册、绑定、发码共用一份规则）。
package contact

import (
	"regexp"
	"strings"
)

var (
	emailRe = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
	// 手机号：中国大陆 11 位，或带国家码的 E.164（+ 开头 8-15 位数字）
	phoneRe = regexp.MustCompile(`^(1[3-9]\d{9}|\+\d{8,15})$`)
)

// NormalizeEmail 去空白、转小写；不合法返回 false。
func NormalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 128 || !emailRe.MatchString(s) {
		return "", false
	}
	return s, true
}

// NormalizePhone 去空格与横线；不合法返回 false。
func NormalizePhone(s string) (string, bool) {
	s = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s))
	if s == "" || !phoneRe.MatchString(s) {
		return "", false
	}
	return s, true
}

// IsEmail / IsPhone 供登录接口猜测账号类型。
func IsEmail(s string) bool { _, ok := NormalizeEmail(s); return ok }
func IsPhone(s string) bool { _, ok := NormalizePhone(s); return ok }
