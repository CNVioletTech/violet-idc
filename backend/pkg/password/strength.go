package password

import (
	"errors"
	"unicode"
)

// MinPasswordLength 最短密码长度。
//
// 8 位是底线而不是目标：6 位纯数字只有 100 万种组合，离线拿到 bcrypt 哈希后
// 单卡几分钟就跑完；本项目的注册接口此前只校验 len >= 6，等于允许 "123456"。
const MinPasswordLength = 8

// ErrPasswordTooWeak 密码不满足强度要求。
//
// 只回一个笼统的错误、不区分"太短"还是"缺数字"：
// 调用方一律翻成 code.PasswordTooWeak（i18n 文案已说明规则），
// 逐条回显会把口令策略的细节告诉批量注册脚本。
var ErrPasswordTooWeak = errors.New("password too weak: at least 8 characters with both letters and digits")

// ValidateStrength 校验密码强度：≥8 位，且同时含字母与数字。
//
// 刻意不强制特殊字符：强制符号会把用户推向 "Password1!" 这类可预测的模式，
// 收益远小于长度带来的收益。也不做字典/常见口令比对——那需要额外的词表和维护，
// 这里只守住最低门槛。
//
// 注册、管理员重置用户密码、子账号建号、自助改密必须统一调用本函数，
// 少一处就是一个能绕开策略的入口。
func ValidateStrength(plain string) error {
	// 按 rune 数而不是字节数：中文密码 3 个字节一个字，
	// 按字节算会让"密码密码"（12 字节）轻松过关，实际只有 4 个字符。
	var (
		length   int
		hasLet   bool
		hasDigit bool
	)
	for _, r := range plain {
		length++
		switch {
		case unicode.IsLetter(r):
			hasLet = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if length < MinPasswordLength || !hasLet || !hasDigit {
		return ErrPasswordTooWeak
	}
	return nil
}
