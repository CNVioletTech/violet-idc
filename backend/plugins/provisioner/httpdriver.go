package provisioner

import (
	"bytes"
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// httpDriverPlugin 通用 HTTP 开通驱动：把六个开通动词转发给任意第三方系统，
// 落地 docs/platform-architecture-v4.md §5.3 的 "provisioner HTTP driver 契约"——
// 第三方用任何语言实现下面几个 webhook 即可接入开通链路，无需写 Go 插件。
//
// ## 对接契约（v2 签名，与 v1 不兼容）
//
// 请求：POST {base_url}{path}，Content-Type: application/json，头部：
//   - X-Smart-Timestamp: Unix 秒
//   - X-Smart-Nonce: 每次请求随机的 32 位十六进制串
//   - X-Smart-Signature: hex(HMAC-SHA256(secret,
//     timestamp + "." + method + "." + urlPath + "." + nonce + "." + rawBody))
//
// 其中 method 为大写 HTTP 方法（恒为 POST），urlPath 是**完整请求路径**——
// 含 base_url 里可能带的前缀，即接收方从请求行里直接读到的那个 path。
//
// v1 只签 timestamp + "." + rawBody，同一份 body 的签名对**任何**动词都成立：
// 拿到一次 /status 的请求就能改写成 /terminate 重放。把 method/path 纳入签名
// 让签名绑定到具体动词，nonce 让接收方能做重放去重。
//
// 接收方必须：校验签名、拒绝时间偏移过大的请求（建议 ±300s）、
// 在偏移窗口内对 nonce 去重（记过的 nonce 直接拒）。
//
// | path         | body                                                        |
// |--------------|-------------------------------------------------------------|
// | /provision   | {order_id,tenant_id,product_id,instance_no,specs,region,billing_cycle,params} |
// | /suspend     | {instance_no,external_id,reason}                            |
// | /unsuspend   | {instance_no,external_id}                                   |
// | /terminate   | {instance_no,external_id,reason}                            |
// | /change-plan | {instance_no,external_id,specs}                             |
// | /status      | {instance_no,external_id}                                   |
//
// 响应统一信封：{"code":0,"message":"","data":{...}}，code!=0 视为失败，
// message 会透传进错误日志。
//   - /provision 的 data: {"external_id":"...","status":"...","access_info":{...}}
//   - /status    的 data: {"status":"running","metrics":{...}}
//   - 其余动词 data 可为空。
//
// 所有调用应幂等：provision 必须用 instance_no 判重，重复调用返回已有资源，否则重试会重复建机——平台按这条契约
// 把开通、变配当成「能安全重试」（见 ProvisionRetrySafe），没拿到结果的会自动重试（文档 docs/provisioner-http-driver.md）。
type httpDriverPlugin struct {
	// cfgOverride 仅测试用：绕开 PluginManager 注入配置
	cfgOverride map[string]string
	// mfOverride 作为「外部插件」登记时用远端清单的名字/标题/版本（见 NewExternalHTTPDriver）
	mfOverride *plugin.Manifest
}

// NewExternalHTTPDriver 把一个按开通驱动契约实现的第三方服务当成独立的外部插件注册：
// 清单来自它自己的 /manifest（type=provisioner），地址与密钥来自后台登记，
// 所有动词与「HTTP 开通驱动」完全一样。这样开通类第三方插件也走"添加外部插件"，
// 商品的资源类型直接选它的标识，不必再手工配置 httpdriver 接入点。
func NewExternalHTTPDriver(mf plugin.Manifest, cfg map[string]string) plugin.Plugin {
	m := mf
	m.Type = plugin.TypeProvisioner
	if len(m.ProductParamSchema) == 0 {
		m.ProductParamSchema = []plugin.ConfigField{
			{Key: "params", Label: "开通参数(JSON)", Type: plugin.FieldTextarea, Help: `原样透传给插件 /provision 的 params 字段`},
		}
	}
	return &httpDriverPlugin{cfgOverride: cfg, mfOverride: &m}
}

// ExternalPlugin 实现 plugin.External：只有 NewExternalHTTPDriver 造出来的实例是外部插件。
func (p *httpDriverPlugin) ExternalPlugin() bool { return p.mfOverride != nil }

func (p *httpDriverPlugin) Manifest() plugin.Manifest {
	if p != nil && p.mfOverride != nil {
		return *p.mfOverride
	}
	return plugin.Manifest{
		Name:        "httpdriver",
		Type:        plugin.TypeProvisioner,
		Title:       "HTTP 开通驱动",
		Version:     "1.0.0",
		Description: "把开通/停机/恢复/删除/变配/查状态转发给第三方 HTTP 服务（HMAC-SHA256 签名），任何语言实现几个 webhook 即可接入",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "服务地址", Type: plugin.FieldText, Required: true, Help: "第三方开通服务根地址，如 https://prov.example.com/hooks"},
			{Key: "secret", Label: "签名密钥", Type: plugin.FieldPassword, Required: true, Secret: true, Help: "双方共享的 HMAC-SHA256 密钥"},
			{Key: "timeout_seconds", Label: "请求超时(秒)", Type: plugin.FieldText, Default: "30", Help: "开通接口如果同步创建资源较慢可调大，上限 180"},
		},
		// 第三方系统的商品参数无法在编译期声明，统一给一个 JSON 透传框
		ProductParamSchema: []plugin.ConfigField{
			{Key: "params", Label: "开通参数(JSON)", Type: plugin.FieldTextarea, Help: `原样透传给第三方 /provision 的 params 字段，如 {"plan":"c2m4","zone":"cn-1"}`},
		},
	}
}

func (p *httpDriverPlugin) cfg() map[string]string {
	if globals.PluginManager == nil {
		if p.cfgOverride != nil {
			return p.cfgOverride
		}
		return map[string]string{}
	}
	if p.cfgOverride == nil {
		return globals.PluginManager.Config("httpdriver")
	}
	// 外部（进程外）开通插件：后台按远端清单 config_schema 填的配置（API Key 等）从
	// 插件管理器按本插件 slug 取，登记时确定的地址/密钥/超时再覆盖上去。
	// 以前只回 cfgOverride，清单声明的配置一个都下发不到插件。
	out := map[string]string{}
	if p.mfOverride != nil {
		for k, v := range globals.PluginManager.Config(p.mfOverride.Name) {
			out[k] = v
		}
	}
	for k, v := range p.cfgOverride {
		out[k] = v
	}
	return out
}

// driverResp 第三方响应信封。
type driverResp struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Data    sonicRaw `json:"data"`
}

// call 签名并转发一个动词；返回信封里的 data。
func (p *httpDriverPlugin) call(ctx context.Context, path string, body map[string]any) ([]byte, error) {
	cfg := p.cfg()
	base := strings.TrimRight(cfg["base_url"], "/")
	if base == "" {
		return nil, errors.New("httpdriver: base_url 未配置")
	}
	if cfg["secret"] == "" {
		return nil, errors.New("httpdriver: 签名密钥未配置")
	}
	raw, err := sonic.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}

	// v2 签名：ts.method.path.nonce.body。签名域覆盖动词和路径，
	// 一次 /status 的签名就不能被改写成 /terminate 重放（v1 只签 ts+body，可以）。
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, err := newNonce()
	if err != nil {
		return nil, fmt.Errorf("httpdriver %s: 生成 nonce 失败: %w", path, err)
	}
	urlPath := req.URL.EscapedPath()
	mac := hmac.New(sha256.New, []byte(cfg["secret"]))
	mac.Write([]byte(ts + "." + http.MethodPost + "." + urlPath + "." + nonce + "."))
	mac.Write(raw)
	sign := hex.EncodeToString(mac.Sum(nil))

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Smart-Timestamp", ts)
	req.Header.Set("X-Smart-Nonce", nonce)
	req.Header.Set("X-Smart-Signature", sign)

	timeout := 30 * time.Second
	if n, err := strconv.Atoi(cfg["timeout_seconds"]); err == nil && n > 0 && n <= 180 {
		timeout = time.Duration(n) * time.Second
	}
	// 不跟随重定向：请求带着驱动配置的凭据头，跟随 302 会把它们送到别处
	resp, err := (&http.Client{
		Timeout:       timeout,
		CheckRedirect: httpx.NoRedirect,
		Transport:     netguard.PluginTransport(), // 拨号阶段拦内网地址
	}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("httpdriver %s: %w", path, err)
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("httpdriver %s: http %d %s", path, resp.StatusCode, truncate(data))
	}
	var env driverResp
	if err := sonic.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("httpdriver %s: 响应不是契约信封: %s", path, truncate(data))
	}
	if env.Code != 0 {
		return nil, fmt.Errorf("httpdriver %s: 第三方返回 code=%d message=%s", path, env.Code, env.Message)
	}
	return env.Data, nil
}

func (p *httpDriverPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	// 商品级 params 是 JSON 字符串，解开后透传；解不开就原样字符串传
	var params any
	if s := anyToStr(req.Extra["params"]); s != "" {
		var obj any
		if err := sonic.Unmarshal([]byte(s), &obj); err == nil {
			params = obj
		} else {
			params = s
		}
	}
	data, err := p.call(ctx, "/provision", map[string]any{
		"order_id":      req.OrderID,
		"tenant_id":     req.TenantID,
		"product_id":    req.ProductID,
		"instance_no":   req.InstanceNo,
		"specs":         req.Specs,
		"region":        req.Region,
		"billing_cycle": req.BillingCycle,
		"params":        params,
	})
	if err != nil {
		return nil, err
	}
	var r struct {
		ExternalID string         `json:"external_id"`
		Status     string         `json:"status"`
		AccessInfo map[string]any `json:"access_info"`
	}
	_ = sonic.Unmarshal(data, &r)
	if r.ExternalID == "" {
		return nil, fmt.Errorf("httpdriver provision: 第三方未返回 external_id: %s", truncate(data))
	}
	if r.Status == "" {
		r.Status = "provisioning"
	}
	return &plugin.ProvisionResult{ExternalID: r.ExternalID, AccessInfo: r.AccessInfo, Status: r.Status}, nil
}

func (p *httpDriverPlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	_, err := p.call(ctx, "/suspend", map[string]any{
		"instance_no": ref.InstanceNo, "external_id": ref.ExternalID, "reason": reason,
	})
	return err
}

func (p *httpDriverPlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	_, err := p.call(ctx, "/unsuspend", map[string]any{
		"instance_no": ref.InstanceNo, "external_id": ref.ExternalID,
	})
	return err
}

func (p *httpDriverPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	_, err := p.call(ctx, "/terminate", map[string]any{
		"instance_no": ref.InstanceNo, "external_id": ref.ExternalID, "reason": reason,
	})
	return err
}

func (p *httpDriverPlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	_, err := p.call(ctx, "/change-plan", map[string]any{
		"instance_no": ref.InstanceNo, "external_id": ref.ExternalID, "specs": newSpecs,
	})
	return err
}

func (p *httpDriverPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	data, err := p.call(ctx, "/status", map[string]any{
		"instance_no": ref.InstanceNo, "external_id": ref.ExternalID,
	})
	if err != nil {
		return nil, err
	}
	var r struct {
		Status  string         `json:"status"`
		Metrics map[string]any `json:"metrics"`
	}
	_ = sonic.Unmarshal(data, &r)
	return &plugin.ResourceStatus{Status: r.Status, Metrics: r.Metrics}, nil
}

// WithConfig 实现 plugin.Configurable：返回绑定接入点配置的独立副本。
func (p *httpDriverPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &httpDriverPlugin{cfgOverride: cfg, mfOverride: p.mfOverride}
}

func init() { plugin.Register(&httpDriverPlugin{}) }

// ProvisionRetrySafe 实现 plugin.RetrySafety（2.6.3.1 R2h）：开通驱动契约要求 /provision 按 instance_no 判重、
// 重复调用返回已有资源（见文件头的契约表）。按契约接入的外部插件（NewExternalHTTPDriver）同样适用。
func (*httpDriverPlugin) ProvisionRetrySafe() bool { return true }

// ChangePlanRetrySafe 实现 plugin.RetrySafety：契约要求所有调用幂等，/change-plan 带的是目标规格（绝对值）。
func (*httpDriverPlugin) ChangePlanRetrySafe() bool { return true }

// Power 实现 plugin.PowerOperator：转发 POST /power {instance_no, external_id, action}。
// 第三方未实现该 webhook 时返回非 0 code 即可，平台会把错误透传给用户。
func (p *httpDriverPlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	_, err := p.call(ctx, "/power", map[string]any{
		"instance_no": ref.InstanceNo, "external_id": ref.ExternalID, "action": action,
	})
	return err
}

// ==================== 快照/备份/防火墙/控制台 转发 ====================
// 契约动词（响应仍为统一信封 {"code":0,"data":{...}}）：
//   POST /snapshot-list     {instance_no, external_id}          → data {snapshots:[{name,description,created_at,current}]}
//   POST /snapshot-create   {instance_no, external_id, name, description}
//   POST /snapshot-delete   {instance_no, external_id, name}
//   POST /snapshot-rollback {instance_no, external_id, name}
//   POST /backup-list       {instance_no, external_id}          → data {backups:[{id,size_bytes,created_at,note}]}
//   POST /backup-create     {instance_no, external_id}
//   POST /backup-restore    {instance_no, external_id, backup_id}
//   POST /backup-delete     {instance_no, external_id, backup_id}
//   POST /firewall-list     {instance_no, external_id}          → data {rules:[FirewallRule]}
//   POST /firewall-add      {instance_no, external_id, rule}
//   POST /firewall-delete   {instance_no, external_id, pos}
//   POST /console           {instance_no, external_id}          → data {console_url}

func refBody(ref plugin.ResourceRef) map[string]any {
	return map[string]any{"instance_no": ref.InstanceNo, "external_id": ref.ExternalID}
}

func (p *httpDriverPlugin) ListSnapshots(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Snapshot, error) {
	data, err := p.call(ctx, "/snapshot-list", refBody(ref))
	if err != nil {
		return nil, err
	}
	var r struct {
		Snapshots []plugin.Snapshot `json:"snapshots"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.Snapshots, nil
}

func (p *httpDriverPlugin) CreateSnapshot(ctx context.Context, ref plugin.ResourceRef, name, description string) error {
	b := refBody(ref)
	b["name"], b["description"] = name, description
	_, err := p.call(ctx, "/snapshot-create", b)
	return err
}

func (p *httpDriverPlugin) DeleteSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	b := refBody(ref)
	b["name"] = name
	_, err := p.call(ctx, "/snapshot-delete", b)
	return err
}

func (p *httpDriverPlugin) RollbackSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	b := refBody(ref)
	b["name"] = name
	_, err := p.call(ctx, "/snapshot-rollback", b)
	return err
}

func (p *httpDriverPlugin) ListBackups(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Backup, error) {
	data, err := p.call(ctx, "/backup-list", refBody(ref))
	if err != nil {
		return nil, err
	}
	var r struct {
		Backups []plugin.Backup `json:"backups"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.Backups, nil
}

func (p *httpDriverPlugin) CreateBackup(ctx context.Context, ref plugin.ResourceRef) error {
	_, err := p.call(ctx, "/backup-create", refBody(ref))
	return err
}

func (p *httpDriverPlugin) RestoreBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	b := refBody(ref)
	b["backup_id"] = backupID
	_, err := p.call(ctx, "/backup-restore", b)
	return err
}

func (p *httpDriverPlugin) DeleteBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	b := refBody(ref)
	b["backup_id"] = backupID
	_, err := p.call(ctx, "/backup-delete", b)
	return err
}

func (p *httpDriverPlugin) ListFirewallRules(ctx context.Context, ref plugin.ResourceRef) ([]plugin.FirewallRule, error) {
	data, err := p.call(ctx, "/firewall-list", refBody(ref))
	if err != nil {
		return nil, err
	}
	var r struct {
		Rules []plugin.FirewallRule `json:"rules"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.Rules, nil
}

func (p *httpDriverPlugin) AddFirewallRule(ctx context.Context, ref plugin.ResourceRef, rule plugin.FirewallRule) error {
	b := refBody(ref)
	b["rule"] = rule
	_, err := p.call(ctx, "/firewall-add", b)
	return err
}

func (p *httpDriverPlugin) DeleteFirewallRule(ctx context.Context, ref plugin.ResourceRef, pos int) error {
	b := refBody(ref)
	b["pos"] = pos
	_, err := p.call(ctx, "/firewall-delete", b)
	return err
}

func (p *httpDriverPlugin) ConsoleURL(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	data, err := p.call(ctx, "/console", refBody(ref))
	if err != nil {
		return "", err
	}
	var r struct {
		ConsoleURL string `json:"console_url"`
	}
	_ = sonic.Unmarshal(data, &r)
	if r.ConsoleURL == "" {
		return "", errors.New("httpdriver: 第三方未返回 console_url")
	}
	// 这个串会被前端直接当跳转地址用：只放行 http(s)，
	// 挡掉 javascript: / data: 这类被接管的第三方服务能塞进来的伪协议
	if !isHTTPURL(r.ConsoleURL) {
		return "", errors.New("httpdriver: console_url 协议非法，仅接受 http(s)")
	}
	return r.ConsoleURL, nil
}

// ==================== 监控曲线/重装/ISO/附加 IP/rDNS 转发 ====================
// 契约动词（响应仍为统一信封 {"code":0,"data":{...}}）：
//   POST /metrics-history {instance_no, external_id, timeframe}  → data {points:[MetricPoint]}
//   POST /os-images       {instance_no, external_id}             → data {images:[{id,name,os}]}
//   POST /reinstall       {instance_no, external_id, image_id, specs, params}
//                                                                → data {external_id,status,access_info}
//   POST /iso-list        {instance_no, external_id}             → data {isos:[{id,name,size_bytes}], current}
//   POST /iso-attach      {instance_no, external_id, iso_id}
//   POST /iso-detach      {instance_no, external_id}
//   POST /ip-list         {instance_no, external_id}             → data {ips:[IPAddress]}
//   POST /ip-attach       {instance_no, external_id, ip}
//   POST /ip-detach       {instance_no, external_id, ip}
//   POST /rdns-set        {instance_no, external_id, ip, name}
//
// 第三方只实现其中一部分也没问题：没实现的 webhook 返回非 0 code，
// 平台会把消息透传给用户。要让功能在前端整块隐藏，见 docs 里的能力探测说明——
// 那是 Go 插件层面的接口断言，HTTP 驱动一律按"全都支持"上报。

func (p *httpDriverPlugin) MetricsHistory(ctx context.Context, ref plugin.ResourceRef, timeframe string) ([]plugin.MetricPoint, error) {
	b := refBody(ref)
	b["timeframe"] = timeframe
	data, err := p.call(ctx, "/metrics-history", b)
	if err != nil {
		return nil, err
	}
	var r struct {
		Points []plugin.MetricPoint `json:"points"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.Points, nil
}

func (p *httpDriverPlugin) ListOSImages(ctx context.Context) ([]plugin.OSImage, error) {
	data, err := p.call(ctx, "/os-images", map[string]any{})
	if err != nil {
		return nil, err
	}
	var r struct {
		Images []plugin.OSImage `json:"images"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.Images, nil
}

func (p *httpDriverPlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	b := refBody(ref)
	b["image_id"] = imageID
	b["specs"] = req.Specs
	b["params"] = req.Extra
	data, err := p.call(ctx, "/reinstall", b)
	if err != nil {
		return nil, err
	}
	var r struct {
		ExternalID string         `json:"external_id"`
		Status     string         `json:"status"`
		AccessInfo map[string]any `json:"access_info"`
	}
	_ = sonic.Unmarshal(data, &r)
	if r.ExternalID == "" {
		r.ExternalID = ref.ExternalID // 第三方原地重装、标识不变时可以不返回
	}
	return &plugin.ProvisionResult{
		ExternalID: r.ExternalID, Status: r.Status, AccessInfo: r.AccessInfo,
	}, nil
}

func (p *httpDriverPlugin) ListISOs(ctx context.Context) ([]plugin.ISOImage, error) {
	data, err := p.call(ctx, "/iso-list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var r struct {
		ISOs []plugin.ISOImage `json:"isos"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.ISOs, nil
}

func (p *httpDriverPlugin) CurrentISO(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	data, err := p.call(ctx, "/iso-list", refBody(ref))
	if err != nil {
		return "", err
	}
	var r struct {
		Current string `json:"current"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.Current, nil
}

func (p *httpDriverPlugin) AttachISO(ctx context.Context, ref plugin.ResourceRef, isoID string) error {
	b := refBody(ref)
	b["iso_id"] = isoID
	_, err := p.call(ctx, "/iso-attach", b)
	return err
}

func (p *httpDriverPlugin) DetachISO(ctx context.Context, ref plugin.ResourceRef) error {
	_, err := p.call(ctx, "/iso-detach", refBody(ref))
	return err
}

func (p *httpDriverPlugin) ListIPs(ctx context.Context, ref plugin.ResourceRef) ([]plugin.IPAddress, error) {
	data, err := p.call(ctx, "/ip-list", refBody(ref))
	if err != nil {
		return nil, err
	}
	var r struct {
		IPs []plugin.IPAddress `json:"ips"`
	}
	_ = sonic.Unmarshal(data, &r)
	return r.IPs, nil
}

func (p *httpDriverPlugin) AttachIP(ctx context.Context, ref plugin.ResourceRef, ip plugin.IPAddress) error {
	b := refBody(ref)
	b["ip"] = ip
	_, err := p.call(ctx, "/ip-attach", b)
	return err
}

func (p *httpDriverPlugin) DetachIP(ctx context.Context, ref plugin.ResourceRef, ip string) error {
	b := refBody(ref)
	b["ip"] = ip
	_, err := p.call(ctx, "/ip-detach", b)
	return err
}

func (p *httpDriverPlugin) SetRDNS(ctx context.Context, ref plugin.ResourceRef, ip, name string) error {
	b := refBody(ref)
	b["ip"], b["name"] = ip, name
	_, err := p.call(ctx, "/rdns-set", b)
	return err
}

// newNonce 生成一次性随机串，随请求头 X-Smart-Nonce 发出并纳入签名域，
// 供接收方在时间窗口内去重。
func newNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := crand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// isHTTPURL 判断是不是可安全交给浏览器跳转的 http(s) 绝对地址。
func isHTTPURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}
