package license

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"
	"sync"
)

// Service 授权服务器在回连响应里附带的「售后服务」信息（接口约定 5.4）。
//
// **只用来显示**：它不在证书签名里，任何放行 / 拦截都不许看它。能不能在线更新由更新服务器
// 联网判断，收费插件能不能用只看证书（Entitled）。授权页拿它显示「服务档位 / 到期日 /
// 能不能在线更新」，插件市场另从目录接口拿同一个形状的对象。
type Service struct {
	Tier     string `json:"tier"`      // 归属账号当前有效档位：community / standard / enterprise / custom
	TierName string `json:"tier_name"` // 给人看的名字，界面直接用（后台接口按看的人的语言从 TierNames 里挑好了再给）
	// TierNames 两种语言的档位名，授权服务器给的 {"zh-CN": "标准版", "en-US": "Standard"}（接口约定 11.2）。
	// 回连是后台定时做的，那一刻不知道看的人用什么语言，所以两种都存下来；给前端时按请求语言挑（ForLang）。
	TierNames          map[string]string `json:"tier_names,omitempty"`
	LicenseService     string            `json:"license_service"`      // 这份授权自己挂的服务：none / active / expired
	Until              int64             `json:"until"`                // 这份授权挂的服务到期时间，Unix 秒；0 = 永久或没挂服务
	SitesMax           int64             `json:"sites_max"`            // 归属账号当前服务的站点数上限
	SitesUsed          int64             `json:"sites_used"`           // 已开通的站点数
	CanUpdate          bool              `json:"can_update"`           // 这份授权现在能不能在线更新
	CanBuyPlugin       bool              `json:"can_buy_plugin"`       // 这份授权现在能不能新买插件
	OfficialDiscountBP int64             `json:"official_discount_bp"` // 官方插件折后占原价的万分比：8000 = 8 折
	RenewURL           string            `json:"renew_url"`            // 续费 / 购买服务的页面，服务端拼好
}

// ParseService 解析服务端给的 service 对象。没给、不是对象、解析不了都返回 nil（老授权服务器不带这个字段）。
//
// 链接只收 http / https：界面会把 renew_url 做成按钮，别的协议（javascript: 之类）一律丢掉。
func ParseService(raw json.RawMessage) *Service {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s[0] != '{' {
		return nil
	}
	var out Service
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	out.RenewURL = SafeLink(out.RenewURL)
	return &out
}

// ForLang 按界面语言挑档位名，返回副本（原对象不动；nil 原样返回 nil）。
//
// lang 是请求的语言（zh / en / en-US / zh-CN …）：en 开头的挑 tier_names 里的英文名，其余挑中文名；
// 授权服务器没给 tier_names（老版本）或里面没有这种语言时，tier_name 保持服务器给的原样。
func (s *Service) ForLang(lang string) *Service {
	if s == nil {
		return nil
	}
	out := *s
	if len(s.TierNames) > 0 {
		out.TierNames = make(map[string]string, len(s.TierNames))
		for k, v := range s.TierNames {
			out.TierNames[k] = v
		}
	}
	if name := pickTierName(s.TierNames, lang); name != "" {
		out.TierName = name
	}
	return &out
}

// pickTierName 在 tier_names 里按语言挑：先找完全一样的键，再找同一语种（en / en-US / en_GB 都算英文，其余都算中文）。
func pickTierName(names map[string]string, lang string) string {
	if len(names) == 0 {
		return ""
	}
	lang = strings.TrimSpace(lang)
	if v := strings.TrimSpace(names[lang]); v != "" {
		return v
	}
	want := langFamily(lang)
	keys := make([]string, 0, len(names))
	for k := range names {
		keys = append(keys, k)
	}
	sort.Strings(keys) // 同一语种有好几个键时挑法固定
	for _, k := range keys {
		if v := strings.TrimSpace(names[k]); v != "" && langFamily(k) == want {
			return v
		}
	}
	return ""
}

func langFamily(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "en" || strings.HasPrefix(l, "en-") || strings.HasPrefix(l, "en_") {
		return "en"
	}
	return "zh"
}

// SafeLink 服务端给的链接只认 http / https，其余返回空串。
func SafeLink(link string) string {
	link = strings.TrimSpace(link)
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return link
}

// 领取免费授权码的页面地址。由授权服务器给（回连响应、查更新被拒时的 claim_url），本程序不写死：
// 给过就记在内存里，授权页拿它做「去领授权码」的按钮；还没给过时为空串，界面就不出这个按钮。
var (
	claimMu  sync.RWMutex
	claimURL string
)

// RememberClaimURL 记下服务端给的领取链接（只认 http / https，空的、不合法的忽略）。
func RememberClaimURL(link string) {
	if link = SafeLink(link); link == "" {
		return
	}
	claimMu.Lock()
	claimURL = link
	claimMu.Unlock()
}

// ClaimURL 最近一次服务端给的领取链接，没给过为空串。
func ClaimURL() string {
	claimMu.RLock()
	defer claimMu.RUnlock()
	return claimURL
}
