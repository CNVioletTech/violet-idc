package notification_config_service

import (
	"strings"

	"github.com/bytedance/sonic"
)

// secretPlaceholder 回显给前端的占位符。与插件配置那边（biz/handler/plugin.ListPlugins）
// 用同一个串：前端已有"看到 ****** 就是已配置、不动它就是不修改"的交互约定，
// 换一个写法只会让两个页面的行为不一致。
const secretPlaceholder = "******"

// secretKeyHints 命中即视为密钥类键（大小写不敏感，子串匹配）。
//
// notification_config.matedata 是个自由 JSON：不同渠道往里塞的东西完全不同
// （SMTP 的 password、短信的 access_key_secret、钉钉/企微的 webhook 里直接带 token、
// 各家的 app_secret / sign_key…）。没有 schema 可依，只能按键名启发式判断。
//
// **刻意宁滥勿缺**：多掩一个键的代价是管理员在页面上看不到它的明文
// （改的时候整串重填即可，Update 里的占位符还原逻辑保证不改就不动）；
// 漏掩一个键的代价是短信通道的 AK/SK 明文躺在一个管理端 GET 响应里，
// 只要有一个只读管理员账号被拿下、或者浏览器里一次截图，通道就归别人了。
var secretKeyHints = []string{
	"password", "passwd", "pwd",
	"secret", "token", "key", "credential", "cert",
	"private", "sign", "salt", "auth", "cookie", "session",
	// webhook 地址本身就是凭据：钉钉/企微/飞书的 webhook URL 里带着 access_token，
	// 拿到就能以这个机器人的身份发消息。
	"webhook", "callback_url",
}

// isSecretKey 判断一个 JSON 键是否属于密钥类。
func isSecretKey(key string) bool {
	k := strings.ToLower(key)
	for _, hint := range secretKeyHints {
		if strings.Contains(k, hint) {
			return true
		}
	}
	return false
}

// maskMetadata 把 metadata JSON 里的密钥类键掩成占位符，返回可回显的 JSON 串。
//
// 解析不了就整串掩掉：这个字段的约定格式是 JSON 对象，解析失败说明里面是
// 我们不认识的东西，而不认识的东西在这个位置最可能的身份就是"某个渠道的密钥串"。
// 掩错了只是看不见（Update 会把占位符还原成原值，数据不会丢），
// 放错了就是明文泄露。
func maskMetadata(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	var v any
	if err := sonic.UnmarshalString(raw, &v); err != nil {
		return secretPlaceholder
	}
	masked := maskValue(v, false)
	out, err := sonic.MarshalString(masked)
	if err != nil {
		return secretPlaceholder
	}
	return out
}

// maskValue 递归掩码。inSecret 表示"这个值挂在一个密钥类键下面"
// —— 此时整棵子树都掩掉（比如 {"credentials": {"ak": "...", "sk": "..."}}，
// 内层键名本身看不出是密钥，但它的父键已经说明了一切）。
func maskValue(v any, inSecret bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = maskValue(val, inSecret || isSecretKey(k))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = maskValue(val, inSecret)
		}
		return out
	case nil:
		return nil
	default:
		// 标量。空串保持原样：掩码的意义是"藏住有值的密钥"，
		// 把空串也写成 ****** 会让前端以为"已配置"，从而不去填它。
		if !inSecret {
			return v
		}
		if s, ok := v.(string); ok && s == "" {
			return ""
		}
		return secretPlaceholder
	}
}

// restoreMaskedMetadata 把前端回传的占位符还原成库里的原值。
//
// 没有它，掩码就是一颗定时炸弹：管理员打开配置页只改了一个"发件人昵称"就保存，
// 前端把整个 metadata 原样回传，其中密钥字段是它读到的 ******，
// 于是库里的 SMTP 口令被覆盖成字面量 "******" —— 通道当场失效，
// 而页面上看起来一切正常（还是显示 ******）。
//
// stored 取不到对应位置的原值时，把这个键**删掉**而不是留下占位符：
// 留下就等于把 "******" 当成真密钥存进去，是同一个故障。
func restoreMaskedMetadata(incoming, stored string) string {
	if strings.TrimSpace(incoming) == "" {
		return incoming
	}
	var inc any
	if err := sonic.UnmarshalString(incoming, &inc); err != nil {
		return incoming // 不是 JSON，没有占位符可还原，原样交给下游
	}
	var old any
	if strings.TrimSpace(stored) != "" {
		if err := sonic.UnmarshalString(stored, &old); err != nil {
			old = nil
		}
	}
	restored, keep := restoreValue(inc, old)
	if !keep {
		return ""
	}
	out, err := sonic.MarshalString(restored)
	if err != nil {
		return incoming
	}
	return out
}

// restoreValue 返回还原后的值，以及这个值是否应当保留（false = 上层应删掉这个键）。
func restoreValue(inc, old any) (any, bool) {
	switch x := inc.(type) {
	case map[string]any:
		oldMap, _ := old.(map[string]any)
		out := make(map[string]any, len(x))
		for k, val := range x {
			v, keep := restoreValue(val, oldMap[k])
			if keep {
				out[k] = v
			}
		}
		return out, true
	case []any:
		// 数组里的占位符没法可靠地按位置对回去（元素可能被增删重排），
		// 整个数组要么原样保留、要么由前端整份重填。
		return x, true
	case string:
		if x == secretPlaceholder {
			if old == nil {
				return nil, false // 库里也没有，不能把占位符当成真值存进去
			}
			return old, true
		}
		return x, true
	default:
		return inc, true
	}
}

// metadataToJSON 把 entity 里的 types.ANY（jsonb 解出来的 map）转成 JSON 串，
// 供 restoreMaskedMetadata 取原值用。
func metadataToJSON(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	out, err := sonic.MarshalString(v)
	if err != nil {
		return ""
	}
	return out
}
