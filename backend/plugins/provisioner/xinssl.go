package provisioner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// xinsslPlugin 对接 XinSSL 开放接口（免费证书 /api/open/v1、付费证书
// /api/open/v1/paid，同一把 X-API-Key），把 SSL 证书做成本平台商品销售。
//
// 对应 SDK：xinssl-free-ssl-sdk-v1.0 / xinssl-paid-ssl-sdk-v1.0（同一响应信封
// {code,message,data}，code==0 成功；/download 直接返回 zip 字节）。
//
// 映射到 provisioner 六个动词：
//   - Provision   → 在 XinSSL 下单（免费：brand+domain；付费：product_id+domains+months）
//     ExternalID = XinSSL 订单号（免费为 order_id，付费为 PCxxxx 证书编号）。
//   - Suspend/Unsuspend → no-op。证书一旦签发无法"停机"，本地计费状态照常流转。
//   - Terminate   → 取消订单（未签发可退回 XinSSL 余额/积分）；已签发的只做本地退订。
//   - ChangePlan  → 不支持（证书不存在升降配，换品牌=重新购买）。
//   - QueryStatus → 订单状态归一：issued→running，pending→provisioning，cancelled→terminated。
//
// 端用户闭环走 plugin.SSLCertOperator（看验证信息 / 触发校验 / 取证书 / 下载 zip），
// 由 /api/v1/service-instances/:id/ssl/* 暴露给客户。
//
// 客户在购买页填域名（CustomerParamSchema），随 specs 进入 ProvisionRequest.Specs。
// 付费通配符只能 DNS 验证；OV/EV 需联系人/公司信息——本插件首版只做 DV
// （csr_mode=auto，私钥由 XinSSL 托管），OV/EV 商品请在 XinSSL 侧人工处理。
type xinsslPlugin struct {
	cfgOverride map[string]string
	// httpClient 惰性构造一次后复用。插件实例是多请求共享的
	// （PluginManager 里一个 name 一个实例，WithConfig 出来的副本也会被并发调用），
	// 原来的"读到 nil 就赋值"是两个 goroutine 可以同时进来的数据竞争。
	httpClient     *http.Client
	httpClientOnce sync.Once
}

const (
	xinsslModeFree = "free"
	xinsslModePaid = "paid"
)

func (*xinsslPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "xinssl",
		Type:        plugin.TypeProvisioner,
		Title:       "XinSSL 证书",
		Version:     "1.0.0",
		Description: "对接 XinSSL 开放接口销售 SSL 证书：客户下单填域名 → 自动在 XinSSL 申请 → 实例页完成域名验证并下载证书。支持免费证书（积分）与付费商业证书（余额）",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "XinSSL 站点地址", Type: plugin.FieldText, Required: true, Help: "站点根地址，如 https://www.xinssl.com，插件自动拼接 /api/open/v1"},
			{Key: "api_key", Label: "API Key", Type: plugin.FieldPassword, Required: true, Secret: true, Help: "XinSSL 用户中心生成的 SecretKey（xssl_ 开头），需已完成实名认证"},
			{Key: "timeout_seconds", Label: "超时(秒)", Type: plugin.FieldNumber, Default: "60"},
		},
		ProductParamSchema: []plugin.ConfigField{
			{Key: "mode", Label: "证书类型", Type: plugin.FieldSelect, Required: true, Default: xinsslModeFree,
				Options: []plugin.Option{
					{Value: xinsslModeFree, Label: "免费证书（积分）"},
					{Value: xinsslModePaid, Label: "付费证书（余额）"},
				}},
			{Key: "brand", Label: "免费证书品牌", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"mode"},
				Help: "证书类型=免费时必填，选项来自 XinSSL /meta"},
			{Key: "product_id", Label: "付费证书产品", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"mode"},
				Help: "证书类型=付费时必填，选项来自 XinSSL /paid/products"},
			{Key: "months", Label: "付费证书时长(月)", Type: plugin.FieldNumber, Default: "12",
				Help: "仅付费证书；免费证书天数由 XinSSL 后台固定"},
			{Key: "validate", Label: "默认验证方式", Type: plugin.FieldSelect, Default: "dns",
				Options: []plugin.Option{
					{Value: "dns", Label: "DNS 解析验证"},
					{Value: "file", Label: "文件验证"},
				},
				Help: "通配符域名只能 DNS 验证；客户下单时可改"},
		},
		CustomerParamSchema: []plugin.ConfigField{
			{Key: "domain", Label: "证书域名", Type: plugin.FieldText, Required: true,
				Help: "一行一个域名，付费多域名证书可填多个；通配符写 *.example.com"},
			{Key: "validate", Label: "验证方式", Type: plugin.FieldSelect,
				Options: []plugin.Option{
					{Value: "dns", Label: "DNS 解析验证"},
					{Value: "file", Label: "文件验证"},
				},
				Help: "不选则用商品默认"},
		},
	}
}

func (p *xinsslPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("xinssl")
}

// WithConfig 实现 plugin.Configurable。
func (*xinsslPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &xinsslPlugin{cfgOverride: cfg}
}

func init() { plugin.Register(&xinsslPlugin{}) }

// ---- HTTP 封装（等价于 SDK 的 request/json）----

type xinsslEnvelope struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Detail  string   `json:"detail"`
	Data    sonicRaw `json:"data"`
}

// root 拼出免费/付费的 API 根：免费 /api/open/v1，付费 /api/open/v1/paid。
// 与 SDK 一致：用户若已把 /api/open/v1 写进 base_url 也兼容。
func (p *xinsslPlugin) root(mode string) (string, error) {
	cfg := p.cfg()
	base := strings.TrimRight(cfg["base_url"], "/")
	if base == "" || cfg["api_key"] == "" {
		return "", errors.New("xinssl: 站点地址/API Key 未配置")
	}
	switch {
	case strings.HasSuffix(base, "/api/open/v1/paid"):
		base = strings.TrimSuffix(base, "/paid")
	case strings.HasSuffix(base, "/api/open/v1"):
	default:
		base += "/api/open/v1"
	}
	if mode == xinsslModePaid {
		base += "/paid"
	}
	return base, nil
}

// raw 发请求并返回原始字节；HTTP >= 400 按 SDK 规则解析 detail/message 报错。
func (p *xinsslPlugin) raw(ctx context.Context, mode, method, path string, payload any, query map[string]string) ([]byte, error) {
	base, err := p.root(mode)
	if err != nil {
		return nil, err
	}
	u := base + path
	if len(query) > 0 {
		q := url.Values{}
		for k, v := range query {
			if v != "" {
				q.Set(k, v)
			}
		}
		u += "?" + q.Encode()
	}
	var body io.Reader
	if payload != nil {
		b, err := sonic.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", p.cfg()["api_key"])
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "smart-xinssl-plugin/1.0")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("xinssl %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if resp.StatusCode >= 400 {
		var env xinsslEnvelope
		msg := resp.Status
		if sonic.Unmarshal(data, &env) == nil {
			if env.Detail != "" {
				msg = env.Detail
			} else if env.Message != "" {
				msg = env.Message
			}
		}
		return nil, fmt.Errorf("xinssl %s %s: http %d %s", method, path, resp.StatusCode, msg)
	}
	return data, nil
}

// call JSON 接口：拆信封，code!=0 报错，返回 data。
func (p *xinsslPlugin) call(ctx context.Context, mode, method, path string, payload any, query map[string]string) ([]byte, error) {
	data, err := p.raw(ctx, mode, method, path, payload, query)
	if err != nil {
		return nil, err
	}
	var env xinsslEnvelope
	if err := sonic.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("xinssl %s: 响应不是 JSON: %s", path, truncate(data))
	}
	if env.Code != 0 {
		msg := env.Message
		if msg == "" {
			msg = "请求失败"
		}
		return nil, fmt.Errorf("xinssl %s: code=%d %s", path, env.Code, msg)
	}
	return env.Data, nil
}

func (p *xinsslPlugin) callMap(ctx context.Context, mode, method, path string, payload any, query map[string]string) (map[string]any, error) {
	data, err := p.call(ctx, mode, method, path, payload, query)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if len(data) > 0 {
		_ = sonic.Unmarshal(data, &out)
	}
	return out, nil
}

func (p *xinsslPlugin) client() *http.Client {
	p.httpClientOnce.Do(func() {
		timeout := 60
		if v, _ := strconv.Atoi(p.cfg()["timeout_seconds"]); v > 0 {
			timeout = v
		}
		if timeout > 180 {
			timeout = 180
		}
		// 不跟随重定向：请求头里带着渠道 API Key，302 到攻击者/第三方域名时
		// Go 默认会把 Authorization 之外的自定义头一起带过去，等于把凭据送出去。
		p.httpClient = &http.Client{
			Timeout:       time.Duration(timeout) * time.Second,
			CheckRedirect: httpx.NoRedirect,
			Transport:     netguard.PluginTransport(), // 拨号阶段拦内网地址
		}
	})
	return p.httpClient
}

// ---- 订单路径：免费挂在 /ssl/orders，付费挂在 /orders ----

func xinsslOrdersPath(mode string) string {
	if mode == xinsslModePaid {
		return "/orders"
	}
	return "/ssl/orders"
}

// modeOf 从 ResourceRef.ExternalID 还原模式：ExternalID 存成 "paid:PC123" / "free:42"。
// 之所以把 mode 编进 ExternalID，是因为后续动词只拿得到 ref，拿不到商品参数
// （运营把商品从免费改付费，也不能影响既有实例）。
func xinsslRef(externalID string) (mode, orderID string) {
	if i := strings.IndexByte(externalID, ':'); i > 0 {
		m := externalID[:i]
		if m == xinsslModeFree || m == xinsslModePaid {
			return m, externalID[i+1:]
		}
	}
	return xinsslModeFree, externalID
}

func xinsslExternalID(mode, orderID string) string {
	return mode + ":" + orderID
}

// ---- 入参整理 ----

// xinsslDomains 客户填的域名：换行/逗号/分号/空格分隔，去空去重。
func xinsslDomains(v any) []string {
	var raw []string
	switch t := v.(type) {
	case string:
		raw = strings.FieldsFunc(t, func(r rune) bool {
			return r == '\n' || r == '\r' || r == ',' || r == ';' || r == ' ' || r == '\t'
		})
	case []any:
		for _, x := range t {
			raw = append(raw, anyToStr(x))
		}
	case []string:
		raw = t
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

func xinsslMode(extra map[string]any) string {
	if anyToStr(extra["mode"]) == xinsslModePaid {
		return xinsslModePaid
	}
	return xinsslModeFree
}

// ---- ProvisionerPlugin ----

func (p *xinsslPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	mode := xinsslMode(req.Extra)
	domains := xinsslDomains(req.Specs["domain"])
	if len(domains) == 0 {
		domains = xinsslDomains(req.Specs["domains"])
	}
	if len(domains) == 0 {
		return nil, errors.New("xinssl provision: 客户未填写证书域名")
	}
	validate := strings.ToLower(strings.TrimSpace(anyToStr(req.Specs["validate"])))
	if validate == "" {
		validate = orDefault(anyToStr(req.Extra["validate"]), "dns")
	}
	for _, d := range domains {
		if strings.HasPrefix(d, "*.") && validate != "dns" {
			// 通配符只能 DNS（SDK README 明示），静默纠正比下单失败友好
			validate = "dns"
			break
		}
	}

	var (
		order map[string]any
		err   error
		info  = map[string]any{"mode": mode, "domains": domains, "validate": validate}
	)
	switch mode {
	case xinsslModePaid:
		productID := extraInt(req.Extra, "product_id")
		if productID <= 0 {
			return nil, errors.New("xinssl provision: 商品未配置 付费证书产品")
		}
		months := extraInt(req.Extra, "months")
		if months <= 0 {
			months = 12
		}
		payload := map[string]any{
			"product_id": productID,
			"months":     months,
			"domains":    domains,
			"validate":   validate,
			"csr_mode":   "auto",
		}
		info["product_id"] = productID
		info["months"] = months
		order, err = p.callMap(ctx, mode, http.MethodPost, "/orders", payload, nil)
	default:
		brand := anyToStr(req.Extra["brand"])
		if brand == "" {
			return nil, errors.New("xinssl provision: 商品未配置 免费证书品牌")
		}
		if len(domains) > 1 {
			return nil, errors.New("xinssl provision: 免费证书只支持单个域名")
		}
		payload := map[string]any{"brand": brand, "domain": domains[0], "validate": validate}
		info["brand"] = brand
		order, err = p.callMap(ctx, mode, http.MethodPost, "/ssl/orders", payload, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("xinssl 下单失败: %w", err)
	}
	orderID := xinsslOrderID(order)
	if orderID == "" {
		return nil, fmt.Errorf("xinssl 下单响应缺少 order_id: %v", order)
	}
	info["order_id"] = orderID
	if ch, ok := order["challenge"]; ok && ch != nil {
		info["challenge"] = ch
	}
	st := xinsslNormalizeStatus(anyToStr(order["status"]))
	return &plugin.ProvisionResult{
		ExternalID: xinsslExternalID(mode, orderID),
		AccessInfo: info,
		Status:     xinsslResourceStatus(st),
	}, nil
}

// xinsslOrderID 从订单数据取编号：付费优先本站证书编号（PCxxxx），再退到 order_id/id。
func xinsslOrderID(order map[string]any) string {
	for _, k := range []string{"order_id", "cert_no", "order_no", "id"} {
		if s := anyToStr(order[k]); s != "" && s != "0" {
			return s
		}
	}
	return ""
}

func (*xinsslPlugin) Suspend(context.Context, plugin.ResourceRef, string) error { return nil }
func (*xinsslPlugin) Unsuspend(context.Context, plugin.ResourceRef) error       { return nil }

// ForwardsSuspend 实现 plugin.SuspendForwarder：证书没法暂停，暂停 / 解除暂停从不发上游。
func (*xinsslPlugin) ForwardsSuspend() bool { return false }

// Terminate 取消订单。已签发的证书渠道侧无法撤销，取消接口会报错——
// 此时视为成功（本地退订照常），只有网络/鉴权类错误才上抛。
func (p *xinsslPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	mode, id := xinsslRef(ref.ExternalID)
	if id == "" {
		return nil
	}
	o, err := p.SSLOrder(ctx, ref)
	if err == nil && (o.Status == plugin.SSLStatusIssued || o.Status == plugin.SSLStatusCancelled) {
		return nil
	}
	_, err = p.call(ctx, mode, http.MethodPost, xinsslOrdersPath(mode)+"/"+url.PathEscape(id)+"/cancel", nil, nil)
	return err
}

func (*xinsslPlugin) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return errors.New("xinssl: 证书不支持变配，请重新购买")
}

func (p *xinsslPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	o, err := p.SSLOrder(ctx, ref)
	if err != nil {
		return nil, err
	}
	return &plugin.ResourceStatus{
		Status: xinsslResourceStatus(o.Status),
		Metrics: map[string]any{
			"ssl_status": o.RawStatus,
			"domains":    o.Domains,
			"expires_at": o.ExpiresAt,
		},
	}, nil
}

// xinsslNormalizeStatus 渠道状态 → plugin.SSLStatus*。
func xinsslNormalizeStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "issued", "complete", "completed", "active", "success":
		return plugin.SSLStatusIssued
	case "cancelled", "canceled", "refunded", "deleted":
		return plugin.SSLStatusCancelled
	case "failed", "rejected", "error", "expired", "revoked":
		return plugin.SSLStatusFailed
	case "":
		return plugin.SSLStatusUnknown
	default:
		// pending / processing / verifying / unpaid 等一律当处理中
		return plugin.SSLStatusPending
	}
}

func xinsslResourceStatus(s string) string {
	switch s {
	case plugin.SSLStatusIssued:
		return "running"
	case plugin.SSLStatusCancelled:
		return "terminated"
	case plugin.SSLStatusFailed:
		return "error"
	default:
		return "provisioning"
	}
}

// ---- SSLCertOperator ----

func xinsslToOrder(id string, m map[string]any) *plugin.SSLOrder {
	o := &plugin.SSLOrder{OrderID: id, Raw: m}
	if v := xinsslOrderID(m); v != "" {
		o.OrderID = v
	}
	o.RawStatus = anyToStr(m["status"])
	o.Status = xinsslNormalizeStatus(o.RawStatus)
	o.Validate = anyToStr(m["validate"])
	if o.Validate == "" {
		o.Validate = anyToStr(m["check_way"])
	}
	for _, k := range []string{"expires_at", "expire_at", "expired_at", "end_time", "valid_to"} {
		if s := anyToStr(m[k]); s != "" {
			o.ExpiresAt = s
			break
		}
	}
	if ds := xinsslDomains(m["domains"]); len(ds) > 0 {
		o.Domains = ds
	} else if d := anyToStr(m["domain"]); d != "" {
		o.Domains = xinsslDomains(d)
	}
	return o
}

func (p *xinsslPlugin) SSLOrder(ctx context.Context, ref plugin.ResourceRef) (*plugin.SSLOrder, error) {
	mode, id := xinsslRef(ref.ExternalID)
	m, err := p.callMap(ctx, mode, http.MethodGet, xinsslOrdersPath(mode)+"/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return nil, err
	}
	return xinsslToOrder(id, m), nil
}

func (p *xinsslPlugin) SSLChallenge(ctx context.Context, ref plugin.ResourceRef) (map[string]any, error) {
	mode, id := xinsslRef(ref.ExternalID)
	return p.callMap(ctx, mode, http.MethodGet, xinsslOrdersPath(mode)+"/"+url.PathEscape(id)+"/challenge", nil, nil)
}

func (p *xinsslPlugin) SSLVerify(ctx context.Context, ref plugin.ResourceRef) (*plugin.SSLOrder, error) {
	mode, id := xinsslRef(ref.ExternalID)
	m, err := p.callMap(ctx, mode, http.MethodPost, xinsslOrdersPath(mode)+"/"+url.PathEscape(id)+"/verify", nil, nil)
	if err != nil {
		return nil, err
	}
	// verify 响应可能只带校验结果不带完整订单；状态缺失时回读一次
	if anyToStr(m["status"]) == "" {
		if o, err := p.SSLOrder(ctx, ref); err == nil {
			for k, v := range m {
				o.Raw["verify_"+k] = v
			}
			return o, nil
		}
	}
	return xinsslToOrder(id, m), nil
}

func (p *xinsslPlugin) SSLCertificate(ctx context.Context, ref plugin.ResourceRef) (*plugin.SSLCertificate, error) {
	mode, id := xinsslRef(ref.ExternalID)
	m, err := p.callMap(ctx, mode, http.MethodGet, xinsslOrdersPath(mode)+"/"+url.PathEscape(id)+"/certificate", nil, nil)
	if err != nil {
		return nil, err
	}
	c := &plugin.SSLCertificate{Raw: m}
	for _, k := range []string{"certificate", "cert", "fullchain", "public_key", "pem"} {
		if s := anyToStr(m[k]); s != "" {
			c.Certificate = s
			break
		}
	}
	for _, k := range []string{"private_key", "key", "privkey"} {
		if s := anyToStr(m[k]); s != "" {
			c.PrivateKey = s
			break
		}
	}
	for _, k := range []string{"chain", "ca", "ca_bundle", "intermediate"} {
		if s := anyToStr(m[k]); s != "" {
			c.Chain = s
			break
		}
	}
	return c, nil
}

func (p *xinsslPlugin) SSLDownload(ctx context.Context, ref plugin.ResourceRef) ([]byte, error) {
	mode, id := xinsslRef(ref.ExternalID)
	return p.raw(ctx, mode, http.MethodGet, xinsslOrdersPath(mode)+"/"+url.PathEscape(id)+"/download", nil, nil)
}

// ---- OptionSource：后台商品参数的 brand / product_id 下拉 ----

func (p *xinsslPlugin) Options(ctx context.Context, field string, params map[string]string) ([]plugin.Option, error) {
	switch field {
	case "brand":
		m, err := p.callMap(ctx, xinsslModeFree, http.MethodGet, "/meta", nil, nil)
		if err != nil {
			return nil, err
		}
		return xinsslOptionsFrom(m["brands"], []string{"key", "brand", "value", "code"}, []string{"name", "title", "label"}), nil
	case "product_id":
		var out []plugin.Option
		for page := 1; page <= 20; page++ {
			m, err := p.callMap(ctx, xinsslModePaid, http.MethodGet, "/products", nil, map[string]string{
				"page": strconv.Itoa(page), "page_size": "100",
			})
			if err != nil {
				return nil, err
			}
			list, _ := m["list"].([]any)
			if list == nil {
				list, _ = m["items"].([]any)
			}
			if len(list) == 0 {
				break
			}
			for _, it := range list {
				row, _ := it.(map[string]any)
				if row == nil {
					continue
				}
				id := anyToStr(row["id"])
				if id == "" {
					id = anyToStr(row["product_id"])
				}
				if id == "" {
					continue
				}
				label := orDefault(anyToStr(row["name"]), anyToStr(row["title"]))
				if brand := anyToStr(row["brand_name"]); brand != "" && !strings.Contains(label, brand) {
					label = brand + " " + label
				}
				if price := anyToStr(row["price"]); price != "" {
					label += " (¥" + price + ")"
				}
				out = append(out, plugin.Option{Value: id, Label: orDefault(label, id)})
			}
			if len(list) < 100 {
				break
			}
		}
		return out, nil
	}
	return nil, nil
}

// xinsslOptionsFrom 把 /meta 里的品牌列表（可能是 [{key,name}] 或 {key:name} 或 ["a","b"]）
// 统一成选项。
func xinsslOptionsFrom(v any, valueKeys, labelKeys []string) []plugin.Option {
	var out []plugin.Option
	switch t := v.(type) {
	case []any:
		for _, it := range t {
			switch row := it.(type) {
			case map[string]any:
				val, label := "", ""
				for _, k := range valueKeys {
					if s := anyToStr(row[k]); s != "" {
						val = s
						break
					}
				}
				for _, k := range labelKeys {
					if s := anyToStr(row[k]); s != "" {
						label = s
						break
					}
				}
				if val != "" {
					out = append(out, plugin.Option{Value: val, Label: orDefault(label, val)})
				}
			case string:
				out = append(out, plugin.Option{Value: row, Label: row})
			}
		}
	case map[string]any:
		for k, val := range t {
			label := anyToStr(val)
			if row, ok := val.(map[string]any); ok {
				label = orDefault(anyToStr(row["name"]), anyToStr(row["title"]))
			}
			out = append(out, plugin.Option{Value: k, Label: orDefault(label, k)})
		}
	}
	return out
}
