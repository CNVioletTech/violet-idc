package notify_service

import "strings"

// 验证码在有效期内就等于一把临时钥匙，而推送记录有日志权限的人都能看：
// 发出去的内容不变，记进 notification_logs 的不带验证码；老数据读出来时也遮掉。

// verifyCodeLogText 验证码通知在推送记录里的正文。
const verifyCodeLogText = "验证码（内容不记录）"

// hideVerifyCode 换掉要落库的标题、正文和失败原因（有的网关会把原文带进报错里）。
func hideVerifyCode(vc string, out outbound, logMsg string) (outbound, string) {
	hide := func(s string) string {
		if vc == "" {
			return s
		}
		return strings.ReplaceAll(s, vc, "***")
	}
	out.Subject, out.Content = hide(out.Subject), verifyCodeLogText
	return out, hide(logMsg)
}

// LogColumn 读 notification_logs 的 subject / content / error 时用的列表达式：验证码通知的正文
// 换成固定说明，标题和失败原因里 4 位以上的数字遮掉（验证码是 4～8 位数字）。
// 查询条件也要用它，不能拿原文比对，和看到的保持一致。alias 是表别名，可空。
func LogColumn(alias, column string) string {
	if alias != "" {
		alias += "."
	}
	col := alias + column
	masked := "regexp_replace(" + col + ", '[0-9]{4,}', '***', 'g')"
	if column == "content" {
		masked = "'" + verifyCodeLogText + "'"
	}
	return "(CASE WHEN " + alias + "event = '" + EventVerifyCode + "' THEN " + masked + " ELSE " + col + " END)"
}
