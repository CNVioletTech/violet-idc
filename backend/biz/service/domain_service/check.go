package domain_service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/ratelimit"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 查询的防刷：
//   - 限频：访客按 IP 每分钟 20 次（突发 10），登录用户按租户每分钟 60 次（突发 30）。一次批量算一次。
//   - 人机验证：访客必须过；登录用户 10 分钟内超过 UserQueryLimit 次后要过。
//     过一次验证发一张「查询通行证」（query_pass），30 分钟内同一 IP 可用 300 次，免得每查一次都弹验证码。

const (
	maxCheckNames = 50
	passTTL       = 30 * time.Minute
	passMaxUses   = 300
	checkCacheTTL = 60 * time.Second
	userWindowTTL = 10 * time.Minute
)

var (
	guestLimiter = ratelimit.NewTokenBucket(20.0/60.0, 10, 10*time.Minute)
	userLimiter  = ratelimit.NewTokenBucket(1.0, 30, 10*time.Minute)
)

// CheckReq 查询入参：关键词 + 后缀（批量组合），或直接给完整域名列表（批量查询框一行一个）。
type CheckReq struct {
	Keyword   string   `json:"keyword"`
	Suffixes  []string `json:"suffixes"`
	Names     []string `json:"names"`
	QueryPass string   `json:"query_pass"`
}

// CheckActor 谁在查。
type CheckActor struct {
	TenantID int64 // 0 = 访客
	IP       string
}

// 查询结果状态。
const (
	CheckAvailable   = "available"
	CheckRegistered  = "registered"
	CheckPremium     = "premium"
	CheckReserved    = "reserved"
	CheckUnsupported = "unsupported" // 后缀不在售
	CheckInvalid     = "invalid"     // 格式不对
	CheckOwned       = "owned"       // 已在本平台（本人或他人名下 / 有进行中的订单）
	CheckError       = "error"       // 上游查询失败，可以重试
)

// CheckItem 一个域名的查询结果。
type CheckItem struct {
	Input       string  `json:"input"`
	Name        string  `json:"name"`
	UnicodeName string  `json:"unicode_name"`
	Suffix      string  `json:"suffix"`
	Status      string  `json:"status"`
	Reason      string  `json:"reason,omitempty"`
	Prices      *Prices `json:"prices,omitempty"`
	MinYears    int     `json:"min_years,omitempty"`
	MaxYears    int     `json:"max_years,omitempty"`
	IsTest      bool    `json:"is_test,omitempty"`
}

// CheckResp 查询结果。
type CheckResp struct {
	List []CheckItem `json:"list"`
	// QueryPass 本次刚过了人机验证时发的通行证，后续查询带上它免验证。
	QueryPass          string `json:"query_pass,omitempty"`
	QueryPassExpiresIn int    `json:"query_pass_expires_in,omitempty"`
}

// buildNames 把请求展开成待查列表（去重、限量）。
func buildNames(req *CheckReq) ([]string, *Err) {
	var inputs []string
	if kw := strings.TrimSpace(req.Keyword); kw != "" {
		// 关键词里自带后缀（example.com）时就按完整域名查
		if strings.ContainsAny(cleanInput(kw), ".") {
			inputs = append(inputs, kw)
		} else {
			label, err := NormalizeKeyword(kw)
			if err != nil {
				return nil, fail(code.DomainInvalidName)
			}
			if len(req.Suffixes) == 0 {
				return nil, failf(code.DomainInvalidRequest, "请选择要查询的后缀")
			}
			for _, s := range req.Suffixes {
				if sfx, err := NormalizeSuffix(s); err == nil {
					inputs = append(inputs, label+sfx)
				}
			}
		}
	}
	for _, n := range req.Names {
		for _, part := range strings.FieldsFunc(n, func(r rune) bool { return r == '\n' || r == ',' || r == ' ' || r == '\t' || r == '，' }) {
			if strings.TrimSpace(part) != "" {
				inputs = append(inputs, part)
			}
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(inputs))
	for _, in := range inputs {
		k := strings.ToLower(strings.TrimSpace(in))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, strings.TrimSpace(in))
	}
	if len(out) == 0 {
		return nil, failf(code.DomainInvalidRequest, "请输入要查询的域名")
	}
	if len(out) > maxCheckNames {
		return nil, failf(code.DomainTooManyNames, "一次最多查 %d 个", maxCheckNames)
	}
	return out, nil
}

// passKey / userCountKey 缓存键。
func passKey(pass string) string       { return "domain:qpass:" + pass }
func userCountKey(tid int64) string    { return "domain:qcount:" + strconv.FormatInt(tid, 10) }
func checkCacheKey(name string) string { return "domain:check:" + name }

// passValid 通行证有效且属于这个 IP，顺带记一次使用。
func passValid(ctx context.Context, pass, ip string) bool {
	pass = strings.TrimSpace(pass)
	if pass == "" || len(pass) > 64 || globals.CacheClient == nil {
		return false
	}
	v, err := globals.CacheClient.Get(ctx, passKey(pass))
	if err != nil || v == "" || v != ip {
		return false
	}
	n, err := globals.CacheClient.Incr(ctx, passKey(pass)+":n")
	if err != nil {
		return true // 计数失败不拦人：通行证本身是对的
	}
	if n == 1 {
		_ = globals.CacheClient.Expire(ctx, passKey(pass)+":n", passTTL)
	}
	return n <= passMaxUses
}

func issuePass(ctx context.Context, ip string) string {
	if globals.CacheClient == nil {
		return ""
	}
	pass := randHex(16)
	if err := globals.CacheClient.Set(ctx, passKey(pass), ip, passTTL); err != nil {
		return ""
	}
	return pass
}

// needCaptcha 这次查询要不要人机验证。
func needCaptcha(ctx context.Context, s Settings, actor CheckActor) bool {
	if actor.TenantID <= 0 {
		return s.GuestCaptcha
	}
	if globals.CacheClient == nil {
		return false
	}
	n, err := globals.CacheClient.Incr(ctx, userCountKey(actor.TenantID))
	if err != nil {
		return false
	}
	if n == 1 {
		_ = globals.CacheClient.Expire(ctx, userCountKey(actor.TenantID), userWindowTTL)
	}
	return int(n) > s.UserQueryLimit
}

// Check 查询域名是否可注册。verifyCaptcha 由 handler 提供（从请求里取验证材料核验）。
func Check(ctx context.Context, actor CheckActor, req *CheckReq, verifyCaptcha func() bool) (*CheckResp, *Err) {
	if req == nil {
		return nil, fail(code.DomainInvalidRequest)
	}
	if !lineSellable(ctx).Available {
		return nil, fail(code.DomainNotEnabled)
	}
	inputs, e := buildNames(req)
	if e != nil {
		return nil, e
	}
	// 限频
	if actor.TenantID > 0 {
		if !userLimiter.Allow("t:" + strconv.FormatInt(actor.TenantID, 10)) {
			return nil, fail(code.DomainRateLimited)
		}
	} else if !guestLimiter.Allow("ip:" + actor.IP) {
		return nil, fail(code.DomainRateLimited)
	}
	resp := &CheckResp{List: make([]CheckItem, 0, len(inputs))}
	s := LoadSettings(ctx)
	if needCaptcha(ctx, s, actor) && !passValid(ctx, req.QueryPass, actor.IP) {
		if verifyCaptcha == nil || !verifyCaptcha() {
			return nil, &Err{Code: code.DomainCaptchaRequired}
		}
		if p := issuePass(ctx, actor.IP); p != "" {
			resp.QueryPass, resp.QueryPassExpiresIn = p, int(passTTL.Seconds())
		}
	}
	resp.List = checkNames(ctx, inputs, s)
	return resp, nil
}

// checkNames 规范化、按后缀归注册商、批量问上游（60 秒缓存）、标价。
func checkNames(ctx context.Context, inputs []string, s Settings) []CheckItem {
	idx := suffixIndex(ctx, true)
	set := suffixSet(idx)
	items := make([]CheckItem, len(inputs))
	byReg := map[string][]int{}
	for i, in := range inputs {
		it := CheckItem{Input: in}
		ascii, uni, err := NormalizeName(in)
		if err != nil {
			it.Status, it.Reason = CheckInvalid, "域名格式不正确"
			items[i] = it
			continue
		}
		it.Name, it.UnicodeName = ascii, uni
		_, sfx, good := splitName(ascii, set)
		it.Suffix = sfx
		if !good {
			it.Status = CheckUnsupported
			if sfx != "" {
				it.Status, it.Reason = CheckInvalid, "只能注册一级主体（如 example"+sfx+"）"
			} else {
				it.Reason = "暂不支持该后缀"
			}
			items[i] = it
			continue
		}
		row := idx[sfx]
		r, rok := registrar(ctx, row.Registrar)
		if !rok || (row.IsTest && isProduction()) {
			it.Status, it.Reason = CheckUnsupported, "暂不支持该后缀"
			items[i] = it
			continue
		}
		p := priced(row, s)
		it.Prices = &p
		it.MinYears, it.MaxYears = yearsRange(row, r)
		it.IsTest = row.IsTest
		items[i] = it
		byReg[row.Registrar] = append(byReg[row.Registrar], i)
	}
	// 平台上已有的（有效域名，或已付款在注册中的）直接标 owned，不用问上游
	var names []string
	for _, idxs := range byReg {
		for _, i := range idxs {
			names = append(names, items[i].Name)
		}
	}
	owned := ownedNames(ctx, names)
	for reg, idxs := range byReg {
		r, _ := registrar(ctx, reg)
		var ask []string
		for _, i := range idxs {
			n := items[i].Name
			if owned[n] {
				items[i].Status, items[i].Reason = CheckOwned, "已被注册"
				continue
			}
			if st, reason, hit := cachedCheck(ctx, n); hit {
				items[i].Status, items[i].Reason = st, reason
				continue
			}
			ask = append(ask, n)
		}
		if len(ask) == 0 || r == nil {
			continue
		}
		results, err := r.P.Check(ctx, ask)
		if err != nil {
			hlog.CtxWarnf(ctx, "domain check: %s 查询失败: %v", reg, err)
		}
		got := map[string]plugin.DomainCheckResult{}
		for _, res := range results {
			got[strings.ToLower(res.Name)] = res
		}
		for _, i := range idxs {
			if items[i].Status != "" {
				continue
			}
			res, has := got[items[i].Name]
			if !has {
				items[i].Status, items[i].Reason = CheckError, "查询失败，请稍后重试"
				continue
			}
			st, reason := checkStatus(res)
			items[i].Status, items[i].Reason = st, reason
			putCheckCache(ctx, items[i].Name, st, reason)
		}
	}
	// 不可注册的不报价（避免前端把「已注册」的也画上价格）
	for i := range items {
		if items[i].Status != CheckAvailable {
			items[i].Prices = nil
		}
	}
	return items
}

func checkStatus(res plugin.DomainCheckResult) (string, string) {
	switch {
	case res.Available:
		return CheckAvailable, ""
	case res.Premium:
		return CheckPremium, "溢价域名，暂不支持在线购买"
	case res.Reason == "reserved":
		return CheckReserved, "保留域名，不能注册"
	case res.Reason == "invalid":
		return CheckInvalid, "域名格式不正确"
	case res.Reason == "unsupported":
		return CheckUnsupported, "暂不支持该后缀"
	}
	return CheckRegistered, "已被注册"
}

func cachedCheck(ctx context.Context, name string) (string, string, bool) {
	if globals.CacheClient == nil {
		return "", "", false
	}
	v, err := globals.CacheClient.Get(ctx, checkCacheKey(name))
	if err != nil || v == "" {
		return "", "", false
	}
	var c [2]string
	if sonic.UnmarshalString(v, &c) != nil {
		return "", "", false
	}
	return c[0], c[1], true
}

func putCheckCache(ctx context.Context, name, st, reason string) {
	if globals.CacheClient == nil {
		return
	}
	raw, _ := sonic.MarshalString([2]string{st, reason})
	_ = globals.CacheClient.Set(ctx, checkCacheKey(name), raw, checkCacheTTL)
}

func dropCheckCache(ctx context.Context, name string) {
	if globals.CacheClient != nil {
		_ = globals.CacheClient.Del(ctx, checkCacheKey(name))
	}
}

// ownedNames 这些域名里哪些已经在平台上（有效记录，或注册/转入中）。
func ownedNames(ctx context.Context, names []string) map[string]bool {
	out := map[string]bool{}
	if len(names) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT name FROM domain_names WHERE name = ANY($1) AND live`, names)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			out[n] = true
		}
	}
	return out
}

// pendingOrderNames 这些域名里哪些挂在别的（未过期的）待支付订单 / 进行中的注册上。
// 同一个域名两个人同时下单，只能有一个成功，另一个会在上游失败后退款——这里先挡掉同一租户重复下单。
func pendingOrderNames(ctx context.Context, tenantID int64, names []string) map[string]bool {
	out := map[string]bool{}
	if len(names) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT i.name FROM domain_order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.tenant_id = $1 AND i.name = ANY($2) AND i.action IN ('register','transfer')
		  AND ((i.status = 'unpaid' AND o.status = 0 AND (o.expires_at IS NULL OR o.expires_at > NOW()))
		       OR i.status IN ('queued','processing','suspended'))`, tenantID, names)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			out[n] = true
		}
	}
	return out
}

// suffixOfName 取域名的后缀行（不要求在售：续费/赎回已有域名时后缀可能已经停售了）。
func suffixOfName(ctx context.Context, ascii string) (*entity.DomainSuffix, bool) {
	idx := suffixIndex(ctx, false)
	_, sfx, good := splitName(ascii, suffixSet(idx))
	if !good {
		return nil, false
	}
	return idx[sfx], true
}
