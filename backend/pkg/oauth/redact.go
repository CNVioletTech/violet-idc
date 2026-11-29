package oauth

import (
	"regexp"
	"strings"
)

// maxLoggedBodyLen 出错时最多往日志里写多少字节的响应体。
//
// 有上限是因为对端不一定回 JSON：网关抽风时回的是几十 KB 的 HTML 错误页、
// WAF 拦截页，甚至是一整个登录页面。原样打进日志，一次登录高峰就能把
// 日志盘写满，而真正有用的信息（HTTP 状态、解析错误）淹在里面。
const maxLoggedBodyLen = 512

// sensitiveJSONFields 响应体里绝不能进日志的字段。
//
// 令牌交换的响应体里就是**令牌本身**：access_token 拿到手就等于拿到这个用户
// 在该平台上的授权，refresh_token 更是可以长期续期。日志会被采集、转发、
// 长期留存，还会被比业务系统宽松得多的一群人看到 —— 把令牌打进日志，
// 等于把它复制到了一个安全等级低得多的系统里。
//
// 这里刻意连 code 一起剥：授权码虽是一次性的，但日志里出现它就意味着
// 有人能在我们重试之前先把它换成令牌。
var sensitiveJSONFields = regexp.MustCompile(
	`(?i)"(access_token|refresh_token|id_token|openid|unionid|client_secret|code|session_key|ticket)"\s*:\s*"[^"]*"`)

// redactBody 把响应体裁成"可以安全写进日志"的样子：先剥敏感字段，再截断。
//
// 顺序不能反：先截断的话，一个被截在中间的 access_token 依然是半个令牌，
// 而正则也认不出这个残缺的键值对了。
func redactBody(body []byte) string {
	s := strings.TrimSpace(string(body))
	if s == "" {
		return "(empty)"
	}
	s = sensitiveJSONFields.ReplaceAllString(s, `"$1":"[REDACTED]"`)
	if len(s) > maxLoggedBodyLen {
		// 按字节截断可能切断多字节字符，转 rune 再截，避免日志里出现乱码。
		rs := []rune(s)
		if len(rs) > maxLoggedBodyLen {
			rs = rs[:maxLoggedBodyLen]
		}
		s = string(rs) + "...(truncated)"
	}
	return s
}
