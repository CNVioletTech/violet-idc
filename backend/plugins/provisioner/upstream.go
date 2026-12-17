package provisioner

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// upstreamPlugin 上下游同构转售的「进货侧」：本平台作为代理商，
// 通过另一套 smart 的开放供货 API（/api/open/v1，HMAC ApiKey 鉴权）
// 采购云资源转售给自己的客户。
//
// 闭环：客户在本平台下单支付 → 本插件在上游 下单+余额支付+开通 →
// ExternalID 记上游实例 ID；客户退订 → 上游退订；升配 → 上游升配订单+支付；
// 客户续费 → 上游续费订单+余额支付（仅预付费，后付费上游按用量计费，没有「续」这回事）。
//
// 计费独立：本平台欠费停机（Suspend）不通知上游——上游按自己的余额/周期
// 对代理商计费，代理商停不停下游客户的机是代理商自己的事。因此
// Suspend/Unsuspend 为 no-op（远端资源保持运行，本地状态照常流转）。
//
// 上游侧要求：代理商租户已通过审核并生成 API Key，且上游余额充足。
type upstreamPlugin struct {
	// cfgOverride 仅测试用：绕开 PluginManager 注入配置
	cfgOverride map[string]string
}

func (*upstreamPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "upstream",
		Type:        plugin.TypeProvisioner,
		Title:       "上游转售(smart)",
		Version:     "1.0.1",
		Description: "对接另一套 smart 平台的开放供货 API：客户下单后自动在上游采购开通（余额支付），续费/退订/升配同步上游。计费与上游独立",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "上游地址", Type: plugin.FieldText, Required: true, Help: "上游平台根地址，如 https://cloud.upstream.com"},
			{Key: "api_key", Label: "API Key ID", Type: plugin.FieldText, Required: true, Help: "上游「代理商中心」生成"},
			{Key: "api_secret", Label: "API Secret", Type: plugin.FieldPassword, Required: true, Secret: true},
			upstreamTZField,
		},
		ProductParamSchema: []plugin.ConfigField{
			{Key: "upstream_product_id", Label: "上游商品ID", Type: plugin.FieldText, Required: true},
			{Key: "billing_type", Label: "上游计费类型", Type: plugin.FieldSelect, Default: "2",
				Options: []plugin.Option{
					{Value: "1", Label: "预付费"},
					{Value: "2", Label: "后付费"},
				}},
			{Key: "billing_cycle", Label: "上游计费周期", Type: plugin.FieldSelect, Default: "1",
				Options: []plugin.Option{
					{Value: "1", Label: "月付"},
					{Value: "2", Label: "季付"},
					{Value: "4", Label: "年付"},
					{Value: "5", Label: "小时"},
				}},
		},
	}
}

func (p *upstreamPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("upstream")
}

// upstreamEnvelope 上游统一响应信封。
type upstreamEnvelope struct {
	Code    int      `json:"code"`
	Success bool     `json:"success"`
	Message string   `json:"message"`
	Data    sonicRaw `json:"data"`
}

// call 按开放 API 契约（v2）签名并调用：
// HMAC-SHA256(secret, ts + nonce + method + path + query + body)，并携带 X-Nonce。
func (p *upstreamPlugin) call(ctx context.Context, method, path string, body any) ([]byte, error) {
	cfg := p.cfg()
	base := strings.TrimRight(cfg["base_url"], "/")
	if base == "" || cfg["api_key"] == "" || cfg["api_secret"] == "" {
		return nil, errors.New("upstream: 上游地址/API Key 未配置")
	}
	var raw []byte
	if body != nil {
		raw, _ = sonic.Marshal(body)
	}
	fullPath := "/api/open/v1" + path
	// v2 签名覆盖 path 与 query（上游 ApiKeyAuth 分别取 c.Path() 与 QueryString()）
	signPath, signQuery := fullPath, ""
	if i := strings.IndexByte(signPath, '?'); i >= 0 {
		signPath, signQuery = fullPath[:i], fullPath[i+1:]
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, fmt.Errorf("upstream: 生成 nonce 失败: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(cfg["api_secret"]))
	mac.Write([]byte(ts))
	mac.Write([]byte(nonce))
	mac.Write([]byte(method))
	mac.Write([]byte(signPath))
	mac.Write([]byte(signQuery))
	mac.Write(raw)

	req, err := http.NewRequestWithContext(ctx, method, base+fullPath, strings.NewReader(string(raw)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", cfg["api_key"])
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Api-Sign", hex.EncodeToString(mac.Sum(nil)))

	// 不跟随重定向：请求带着上游平台的凭据，跟随 302 会把它们送到别处
	resp, err := (&http.Client{
		Timeout:       60 * time.Second,
		CheckRedirect: httpx.NoRedirect,
		Transport:     netguard.PluginTransport(), // 拨号阶段拦内网地址
	}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream %s %s: http %d %s", method, path, resp.StatusCode, truncate(data))
	}
	var env upstreamEnvelope
	if err := sonic.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("upstream %s: 响应解析失败: %s", path, truncate(data))
	}
	if !env.Success {
		return nil, fmt.Errorf("upstream %s: code=%d %s", path, env.Code, env.Message)
	}
	return env.Data, nil
}

// findInstanceByOrder 在上游实例列表里找出**本次订单**开出来的那台。
//
// 原来这里取的是"列表最新一条"。那个假设（单代理商账号、操作串行）在
// 并发下单时不成立：两个客户同时下单，回读拿到的可能是对方那台，
// ExternalID 就此错位——之后的退订/升配全打在别人的机器上。
// 上游 /instances 每行都带 order_id（见 docs/open-api.md），按它精确匹配；
// 匹配不到就报错，绝不退回"猜一个最新的"。
func (p *upstreamPlugin) findInstanceByOrder(ctx context.Context, orderID int64) (int64, map[string]any, error) {
	// 开通是异步的，实例不一定已经出现在列表里；限于本轮不引入轮询，
	// 一次取够一页，避免刚好被别人的实例挤出第一条。
	data, err := p.call(ctx, http.MethodGet, "/instances?page=1&limit=50", nil)
	if err != nil {
		return 0, nil, err
	}
	var r struct {
		List []map[string]any `json:"list"`
	}
	_ = sonic.Unmarshal(data, &r)
	for _, it := range r.List {
		if int64(anyToFloat(it["order_id"])) == orderID {
			return int64(anyToFloat(it["id"])), it, nil
		}
	}
	return 0, nil, fmt.Errorf("upstream: 未在上游实例列表里找到订单 %d 对应的实例（可能仍在开通中）", orderID)
}

func (p *upstreamPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	pp := req.Extra
	upProduct := extraInt(pp, "upstream_product_id")
	if upProduct <= 0 {
		return nil, errors.New("upstream provision: 商品未配置 上游商品ID")
	}
	billingType := extraInt(pp, "billing_type")
	if billingType <= 0 {
		billingType = 2
	}
	billingCycle := extraInt(pp, "billing_cycle")
	if billingCycle <= 0 {
		billingCycle = 1
	}

	// 1. 上游下单（规格原样透传）。
	// 上游 POST /orders 直接返回 order_id（见 docs/open-api.md），用它，
	// 不要再去列表里"取最新一条"猜——并发下单时会猜到别人的单。
	data, err := p.call(ctx, http.MethodPost, "/orders", map[string]any{
		"product_id":    upProduct,
		"specs":         req.Specs,
		"billing_type":  billingType,
		"billing_cycle": billingCycle,
	})
	if err != nil {
		return nil, fmt.Errorf("upstream 下单失败: %w", err)
	}
	var created struct {
		OrderID int64 `json:"order_id"`
	}
	_ = sonic.Unmarshal(data, &created)
	orderID := created.OrderID
	if orderID <= 0 {
		return nil, errors.New("upstream 下单失败: 上游未返回 order_id")
	}

	// 2. 余额支付（触发上游开通）
	if _, err := p.call(ctx, http.MethodPost, fmt.Sprintf("/orders/%d/pay", orderID),
		map[string]any{"pay_method": "balance"}); err != nil {
		return nil, fmt.Errorf("upstream 支付失败(检查上游余额): %w", err)
	}

	// 3. 回读上游实例（按订单精确匹配，不是"取最新一条"）
	instID, inst, err := p.findInstanceByOrder(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("upstream 回读实例失败(订单 %d 已支付，需人工核对): %w", orderID, err)
	}
	return &plugin.ProvisionResult{
		ExternalID: strconv.FormatInt(instID, 10),
		AccessInfo: map[string]any{
			"upstream_order_id": orderID,
			"upstream_name":     anyToStr(inst["name"]),
		},
		Status:         "provisioning",
		UpstreamExpiry: p.instExpiry(inst, true),
	}, nil
}

// Suspend/Unsuspend：no-op。本地欠费停机不通知上游（计费独立，见包注释）。
func (*upstreamPlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	return nil
}

func (*upstreamPlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	return nil
}

func (p *upstreamPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	_, err := p.call(ctx, http.MethodDelete, "/instances/"+ref.ExternalID, nil)
	return err
}

// ChangePlan 上游升配：生成升配订单并余额支付。
func (p *upstreamPlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	data, err := p.call(ctx, http.MethodPost, "/instances/"+ref.ExternalID+"/upgrade",
		map[string]any{"specs": newSpecs})
	if err != nil {
		return fmt.Errorf("upstream 升配下单失败: %w", err)
	}
	var r struct {
		OrderId int64 `json:"order_id"`
	}
	_ = sonic.Unmarshal(data, &r)
	if r.OrderId <= 0 {
		// 免支付升配（order_id=0），已生效
		return nil
	}
	if _, err := p.call(ctx, http.MethodPost, fmt.Sprintf("/orders/%d/pay", r.OrderId),
		map[string]any{"pay_method": "balance"}); err != nil {
		return fmt.Errorf("upstream 升配支付失败: %w", err)
	}
	return nil
}

// upstreamCycleMonths 开放 API 的 billing_cycle 编码 → 月数（5=小时，不按月续）。
var upstreamCycleMonths = map[int]int{1: 1, 2: 3, 3: 6, 4: 12}

// Renew 实现 plugin.Renewer（没有商品参数时的入口，按商品参数的默认值处理）。
func (p *upstreamPlugin) Renew(ctx context.Context, ref plugin.ResourceRef, billingCycle string, periods int) error {
	return p.RenewWithParams(ctx, ref, billingCycle, periods, nil)
}

// RenewWithParams 实现 plugin.RenewerWithParams：下游客户续费后把上游那一份也续上。
//
// 原先没有实现 Renewer：客户在本平台续了费，上游实例照旧按原到期日过期停机。
//
// 上游 POST /instances/:id/renew 的 billing_cycle **只做校验**，续费周期始终沿用
// 上游实例自身的周期（docs/open-api.md 3.1），能控制的只有期数。所以按月数换算：
// 本地续了几个月，就在上游续够这么多个月，除不尽向上取整——宁可多续一点，
// 也不能让上游比本地先到期（那是代理商的客户被停机）。
// 续费不会自动扣款，拿到订单后用余额支付，与开通、升配同一口径。
//
// 后付费（billing_type=2，也是商品参数的默认值）的上游实例按用量计费，不需要续，直接返回。
func (p *upstreamPlugin) RenewWithParams(ctx context.Context, ref plugin.ResourceRef, billingCycle string, periods int, params map[string]any) error {
	billingType := extraInt(params, "billing_type")
	if billingType <= 0 {
		billingType = 2
	}
	if billingType != 1 {
		return nil
	}
	if periods <= 0 {
		periods = 1
	}
	upCycle := extraInt(params, "billing_cycle")
	if upCycle <= 0 {
		upCycle = 1
	}
	upMonths := upstreamCycleMonths[upCycle]
	if upMonths == 0 {
		return fmt.Errorf("upstream 续费: 上游计费周期 %d 不是按月计的周期（如按小时），无法按期续费，请人工核对上游实例到期时间", upCycle)
	}
	localMonths := mfCycleMonths(billingCycle) * periods
	if localMonths <= 0 {
		return fmt.Errorf("upstream 续费: 本地周期「%s」无法换算成月数，上游未续费，请人工核对", billingCycle)
	}
	upPeriods := (localMonths + upMonths - 1) / upMonths
	return p.renewPeriods(ctx, ref.ExternalID, upCycle, upPeriods)
}

// renewPeriods 在上游续 n 期：下续费单（期数一次带上）→ 余额支付。
func (p *upstreamPlugin) renewPeriods(ctx context.Context, ext string, upCycle, n int) error {
	data, err := p.call(ctx, http.MethodPost, "/instances/"+ext+"/renew",
		map[string]any{"billing_cycle": upCycle, "periods": n})
	if err != nil {
		return fmt.Errorf("upstream 续费下单失败: %w", err)
	}
	var r struct {
		OrderID int64 `json:"order_id"`
	}
	_ = sonic.Unmarshal(data, &r)
	if r.OrderID <= 0 {
		return errors.New("upstream 续费下单失败: 上游未返回 order_id")
	}
	if _, err := p.call(ctx, http.MethodPost, fmt.Sprintf("/orders/%d/pay", r.OrderID),
		map[string]any{"pay_method": "balance"}); err != nil {
		return fmt.Errorf("upstream 续费支付失败(检查上游余额，订单 %d 已生成): %w", r.OrderID, err)
	}
	return nil
}

// RenewUntil 实现 plugin.RenewerUntil：先读上游实例的到期时间（GET /instances/:id 的 expire_at），
// 已经够到本地新到期时间就不续；不够才续，只续差的那几期（按上游周期的月数算，一次下单带上期数），
// 续完重读一次 expire_at 核对（plugin.RenewVerify），对不上转待人工（复查第三轮 S-B）。
//
// 后付费（billing_type 不是 1）不用续。到期时间的键缺失、格式认不出、远得不合理、上游周期不按月、超上限、
// 续完核对不上，返回 ErrNeedsManual 转待人工；键在但值为空表示上游不按到期管（一次性），不续。
// 读实例失败返回普通错误，平台退避重试。
func (p *upstreamPlugin) RenewUntil(ctx context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	billingType := extraInt(target.Params, "billing_type")
	if billingType <= 0 {
		billingType = 2
	}
	if billingType != 1 {
		return &plugin.RenewOutcome{NoExpiry: true}, nil
	}
	due, err := p.readExpire(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	if due.IsZero() {
		return &plugin.RenewOutcome{NoExpiry: true}, nil
	}
	if err := plugin.CheckUpstreamDue(due, target.Until); err != nil {
		return nil, err
	}
	if !due.Before(target.Until) {
		return &plugin.RenewOutcome{UpstreamBefore: due, UpstreamAfter: due}, nil
	}
	upCycle := extraInt(target.Params, "billing_cycle")
	if upCycle <= 0 {
		upCycle = 1
	}
	upMonths := upstreamCycleMonths[upCycle]
	if upMonths == 0 {
		return nil, fmt.Errorf("%w：上游计费周期 %d 不是按月计的周期（如按小时），没法按期续", plugin.ErrNeedsManual, upCycle)
	}
	at := plugin.MonthsStep(due, upMonths)
	n, _, err := plugin.RenewPeriods(due, target, at)
	if err != nil {
		return nil, err
	}
	if n == 0 { // 只差不到容差（见 plugin.RenewTolerance），算已经够了
		return &plugin.RenewOutcome{UpstreamBefore: due, UpstreamAfter: due}, nil
	}
	if err := p.renewPeriods(ctx, ref.ExternalID, upCycle, n); err != nil {
		return nil, err
	}
	// 续完重读核对：上游开了消息队列时续费是后台异步处理的，马上读常常还是旧值——没往后走就隔一两秒再读，
	// 合计最多等 10 秒（plugin.ReadAdvanced，复查第四轮 N-1）。读失败按普通失败（重试时先读再续，不会重复续）；
	// 等过之后仍没往后走、续完还不够转待人工
	got, err := plugin.ReadAdvanced(ctx, due, func() (time.Time, error) { return p.readExpire(ctx, ref.ExternalID) })
	if err != nil {
		return nil, fmt.Errorf("在上游续了 %d 期，重读到期日失败（重试时先读再续）: %w", n, err)
	}
	if err := plugin.RenewVerify(due, got, n, target, at); err != nil {
		return nil, err
	}
	return &plugin.RenewOutcome{UpstreamBefore: due, Periods: n, UpstreamAfter: got}, nil
}

// readExpire 读上游实例的到期时间（GET /instances/:id 的 expire_at，兼容旧键 expires_at；不带时区的按接入点配置的
// 上游时区解析）。读实例失败返回普通错误；键缺失、格式认不出、上游时区配置认不出返回包着 ErrNeedsManual 的错误；
// 键在但值为空（一次性）返回零值。
func (p *upstreamPlugin) readExpire(ctx context.Context, ext string) (time.Time, error) {
	loc, err := upstreamLocOf(p.cfg())
	if err != nil {
		return time.Time{}, err
	}
	data, err := p.call(ctx, http.MethodGet, "/instances/"+ext, nil)
	if err != nil {
		return time.Time{}, err
	}
	var inst map[string]any
	if err := sonic.Unmarshal(data, &inst); err != nil || inst == nil {
		return time.Time{}, fmt.Errorf("upstream 读实例失败: 响应解析不了: %s", truncate(data))
	}
	return upstreamInstExpire(inst, loc)
}

// upstreamInstExpire 从上游实例信息里取到期时间（readExpire 和后台「上游到期」共用一套解析，口径见 readExpire）。
func upstreamInstExpire(inst map[string]any, loc *time.Location) (time.Time, error) {
	_, hasNew := inst["expire_at"]
	_, hasOld := inst["expires_at"]
	if !hasNew && !hasOld {
		return time.Time{}, fmt.Errorf("%w：上游实例信息里没有 expire_at，读不到上游到期日，不盲续", plugin.ErrNeedsManual)
	}
	s := strings.TrimSpace(upstreamExpireAt(inst))
	if s == "" {
		return time.Time{}, nil
	}
	due, ok := upstreamTime(s, loc)
	if !ok {
		return time.Time{}, fmt.Errorf("%w：上游 expire_at 的格式认不出（%q），读不到上游到期日，不盲续", plugin.ErrNeedsManual, s)
	}
	return due, nil
}

// upstreamTime 解析本平台开放 API 给的时间："2006-01-02 15:04:05"（不带时区：上游按它服务器进程的时区格式化，
// 这里按 loc 即接入点配置的上游时区解析，默认东八区，复查第四轮 N-2），也认 RFC3339（带时区，不看 loc）；
// 纯日期按 loc 的当天 0 点算（同老财务）。
func upstreamTime(s string, loc *time.Location) (time.Time, bool) {
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return dateOnly(s, loc)
}

func (p *upstreamPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	data, err := p.call(ctx, http.MethodGet, "/instances/"+ref.ExternalID, nil)
	if err != nil {
		return nil, err
	}
	var inst map[string]any
	_ = sonic.Unmarshal(data, &inst)
	// 上游实例 status: 1运行 2暂停 3过期 4终止
	status := "unknown"
	switch int(anyToFloat(inst["status"])) {
	case 1:
		status = "running"
	case 2:
		status = "suspended"
	case 3:
		status = "expired"
	case 4:
		status = "terminated"
	}
	return &plugin.ResourceStatus{Status: status, Metrics: map[string]any{
		"upstream_expires_at": upstreamExpireAt(inst),
	}, UpstreamExpiry: p.instExpiry(inst, false)}, nil
}

// instExpiry 上游实例信息里顺带的到期时间（给后台「上游到期」列记）；取不出（键缺失、格式认不出、
// 上游时区配置认不出）返回 nil，平台保留上一次读到的。onlyDated 为 true 时值为空也返回 nil：
// 开通刚回读到的实例上游可能还没写到期时间，不能当成「不限期」。
func (p *upstreamPlugin) instExpiry(inst map[string]any, onlyDated bool) *plugin.UpstreamExpiry {
	if inst == nil {
		return nil
	}
	loc, err := upstreamLocOf(p.cfg())
	if err != nil {
		return nil
	}
	due, err := upstreamInstExpire(inst, loc)
	if err != nil || (onlyDated && due.IsZero()) {
		return nil
	}
	return plugin.NewUpstreamExpiry(due)
}

// upstreamExpireAt 上游实例的到期时间原文。本平台开放 API 的 GET /instances/:id 回的键是 expire_at
// （格式 "2006-01-02 15:04:05"，不带时区，按上游服务器所在时区）；以前这里读的是 expires_at，
// 对着真实上游永远是空的（测试夹具也写错了同一个键）。老键留作兼容。
func upstreamExpireAt(inst map[string]any) string {
	if v := anyToStr(inst["expire_at"]); v != "" {
		return v
	}
	return anyToStr(inst["expires_at"])
}

// WithConfig 实现 plugin.Configurable：返回绑定接入点配置的独立副本。
func (*upstreamPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &upstreamPlugin{cfgOverride: cfg}
}

func init() { plugin.Register(&upstreamPlugin{}) }
