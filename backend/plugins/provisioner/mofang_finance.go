package provisioner

// mofangFinancePlugin 从「老魔方财务 3.x」上游进货（进货侧）。
//
// 老财务闭源，但魔方 v10 的下游代码里保留了一整个对接老财务上游的分支
// （ResModuleLogic::createAccount 等的 finance 分支），也就是老财务之间
// 「无限代理」用的协议。本插件照它实现：
//
//	POST /zjmf_api_login        → 顶层 jwt
//	POST /cart/clear            (downstream_* 身份，兼作幂等探针，回 hostid / invoiceid)
//	POST /cart/add_to_shop      {pid, billingcycle, host, password, configoption, customfield}
//	POST /cart/settle           → data.hostid[0] / data.invoiceid
//	POST /apply_credit          {invoiceid, use_credit=1}  成功码 1001
//	POST /apply_credit_limit    余额不够时试信用额，成功码 1001
//
// ExternalID = 上游 host id。开通异步（Pending → Active），用 /host/header 轮询。
//
// 与 zjmf 插件同一套计费决策：本地欠费停机默认不通知上游；续费实现 plugin.Renewer。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

type mofangFinancePlugin struct {
	cfgOverride map[string]string
	mu          sync.Mutex
	client      *mfapi.Client

	// 快照 / 备份列表的短缓存（见 mofang_finance_snap.go snapItems）
	snapMu    sync.Mutex
	snapCache map[string]finSnapCached
}

// mfFinanceCycles 老财务的周期词汇（与 3.7.6 库里 shd_host.billingcycle 的取值一致）。
var mfFinanceCycles = []plugin.Option{
	{Value: "monthly", Label: "月付"},
	{Value: "quarterly", Label: "季付"},
	{Value: "semiannually", Label: "半年付"},
	{Value: "annually", Label: "年付"},
	{Value: "biennially", Label: "两年付"},
	{Value: "triennially", Label: "三年付"},
	{Value: "hour", Label: "小时"},
	{Value: "day", Label: "天"},
	{Value: "onetime", Label: "一次性"},
	{Value: "free", Label: "免费"},
	{Value: "ontrial", Label: "试用"},
}

func (*mofangFinancePlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "mofang_finance",
		Type:        plugin.TypeProvisioner,
		Title:       "魔方财务(老财务)上游",
		Version:     "1.0.4",
		Description: "从一套老版魔方财务 3.x 进货转售：客户下单后自动在上游下单+余额支付+开通，续费/退订同步上游。计费与上游独立",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "上游地址", Type: plugin.FieldText, Required: true, Help: "上游站点根地址，如 https://www.example.com（登录路径固定为 /zjmf_api_login）"},
			{Key: "username", Label: "上游客户账号", Type: plugin.FieldText, Required: true, Help: "我们在上游注册的客户登录名"},
			{Key: "api_password", Label: "API 密码", Type: plugin.FieldPassword, Required: true, Secret: true, Help: "上游客户的「魔方财务 API 密码」（客户资料里开启 API 后设置，不是登录密码）"},
			{Key: "downstream_url", Label: "本站回推地址", Type: plugin.FieldText, Help: "填 https://本站域名/zjmf/downstream（本站在这里接收上游 /api/host/sync 回推，收到后立即拉取主机信息）；留空则不回推，靠平台定时轮询"},
			{Key: "suspend_passthrough", Label: "暂停透传", Type: plugin.FieldSelect, Default: "0",
				Options: []plugin.Option{{Value: "0", Label: "不透传（默认，计费独立）"}, {Value: "1", Label: "透传（本地停机时上游同步暂停）"}}},
			financeTZField,
		},
		ProductParamSchema: []plugin.ConfigField{
			{Key: "upstream_pid", Label: "上游商品", Type: plugin.FieldSelect, Required: true, Remote: true, Help: "从上游商品目录选择（GET /api/product/list）"},
			{Key: "billingcycle", Label: "上游周期（兜底）", Type: plugin.FieldSelect, Options: mfFinanceCycles,
				Help: "开通/续费按客户在本站选的周期提交（月付→monthly、年付→annually…）；只有本地周期在老财务里没有对应物（如按小时）时才用这里填的周期"},
			{Key: "configoption", Label: "固定配置项(JSON)", Type: plugin.FieldTextarea,
				Help: `上游可配置选项：键是上游配置项 id，值是子项 id 或数量。示例：{"12":"34","15":"2"}`},
			{Key: "spec_map", Label: "规格映射(JSON)", Type: plugin.FieldTextarea,
				Help: `本地规格 code → 上游配置项 id。客户选的规格按此并入 configoption，示例：{"cpu":"12","memory_gb":"13"}`},
			{Key: "customfield", Label: "自定义字段(JSON)", Type: plugin.FieldTextarea,
				Help: `上游商品自定义字段值，键是上游字段 id：{"3":"备注"}`},
			{Key: "host_prefix", Label: "主机名前缀", Type: plugin.FieldText, Help: "提交给上游的主机名 = 前缀 + 本地实例编号；留空只用实例编号"},
		},
	}
}

func (*mofangFinancePlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &mofangFinancePlugin{cfgOverride: cfg}
}

func (p *mofangFinancePlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("mofang_finance")
}

func (p *mofangFinancePlugin) api() (*mfapi.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		return p.client, nil
	}
	cfg := p.cfg()
	if cfg["base_url"] == "" || cfg["username"] == "" || cfg["api_password"] == "" {
		return nil, errors.New("mofang_finance: 上游地址/客户账号/API 密码未配置")
	}
	p.client = &mfapi.Client{
		Kind:     mfapi.KindFinance,
		BaseURL:  cfg["base_url"],
		Username: cfg["username"],
		Password: cfg["api_password"],
	}
	return p.client, nil
}

// ---- 开通 ----

func (p *mofangFinancePlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	pid := extraInt(req.Extra, "upstream_pid")
	if pid <= 0 {
		return nil, errors.New("mofang_finance provision: 商品未配置 上游商品")
	}
	cycle := financeCycle(req.BillingCycle, req.Extra)
	if cycle == "" {
		return nil, fmt.Errorf("mofang_finance provision: 本地周期「%s」无法对应到老财务周期，且商品参数未配置兜底周期", req.BillingCycle)
	}
	configOpt := parseJSONObject(req.Extra["configoption"])
	applySpecMap(configOpt, parseJSONObject(req.Extra["spec_map"]), req.Specs)
	customField := parseJSONObject(req.Extra["customfield"])
	mergeCustomFields(customField, req.Extra["custom_fields"]) // 下单时填的自定义字段转发给上游
	ds := newDownstreamIdentity(p.cfg(), p.cfg()["api_password"], req)
	identity := map[string]any{
		"downstream_url":   ds.URL,
		"downstream_token": ds.Token,
		"downstream_id":    ds.HostID,
	}
	hostname := strings.TrimSpace(anyToStr(req.Extra["host_prefix"])) + req.InstanceNo
	password, err := randPassword()
	if err != nil {
		return nil, err
	}
	result := func(hostID int64, invoiceID int64) *plugin.ProvisionResult {
		access := map[string]any{plugin.AccessHostname: hostname, accessDownstreamHostID: ds.HostID}
		if invoiceID > 0 {
			access["upstream_invoice_id"] = invoiceID
		}
		return &plugin.ProvisionResult{ExternalID: strconv.FormatInt(hostID, 10), AccessInfo: access, Status: "provisioning"}
	}

	// 上游一个账号只有一个购物车：从清空到结算返回，一次只能有一单（见 upstream_cart_lock.go）
	unlockCart, err := lockUpstreamCart(ctx, p.cfg()["base_url"], p.cfg()["username"])
	if err != nil {
		return nil, err
	}
	defer unlockCart()

	// 1. 清购物车 + 幂等探针：上游按 downstream_token + id 认出已下过的单
	probe, err := c.Call(ctx, http.MethodPost, "cart/clear", identity)
	if err != nil {
		return nil, err
	}
	switch {
	case probe.OK() && probe.Int("invoiceid") > 0:
		// 上次结算成功但没付：付这张账单（后面不碰购物车了）
		unlockCart()
		pay := map[string]any{"invoiceid": probe.Int("invoiceid"), "use_credit": 1, "enough": 1}
		for k, v := range identity {
			pay[k] = v
		}
		paid, err := c.Call(ctx, http.MethodPost, "apply_credit", pay)
		if err != nil {
			return nil, err
		}
		if paid.Status != mfapi.StatusFinancePaid {
			return nil, paid.Error("mofang_finance provision: 上游未付账单支付失败（检查上游余额）")
		}
		hostID := firstListInt(paid.List("data", "hostid"))
		if hostID <= 0 {
			hostID = probe.Int("hostid")
		}
		if hostID <= 0 {
			return nil, fmt.Errorf("mofang_finance provision: 上游支付成功但未返回 hostid: %s", string(paid.Body))
		}
		return result(hostID, probe.Int("invoiceid")), nil
	case probe.OK() && probe.Int("hostid") > 0 && financeProbeAdopts(probe):
		// 已经开过了（上次的结果没落回来）
		return result(probe.Int("hostid"), 0), nil
	case !probe.OK():
		// 「订单已开通」且带 hostid：上次其实成功了。魔方下游只在 Active 时认，
		// 我们只要主机还在（未删除/取消）就认——Pending 交给轮询，Failed 由轮询报错，
		// 否则平台每次重试都被上游拒绝，永远落不回结果。
		if hostID := probe.Int("hostid"); hostID > 0 && !mfHostGone(probe.Str("domainstatus")) {
			return result(hostID, 0), nil
		}
		return nil, probe.Error("mofang_finance provision: 上游购物车清理失败")
	}

	// 2. 加购（先核一遍数量型 / 是否 / 区域配置项：旧版同步的商品取值是子项 id）
	if err := checkFinanceConfigOptions(ctx, c, pid, configOpt); err != nil {
		return nil, err
	}
	cart := map[string]any{
		"pid":          pid,
		"billingcycle": cycle,
		"host":         hostname,
		"password":     password,
		"currencyid":   1,
		"qty":          1,
		"configoption": configOpt,
		"customfield":  customField,
	}
	added, err := c.Call(ctx, http.MethodPost, "cart/add_to_shop", cart)
	if err != nil {
		return nil, err
	}
	if !added.OK() {
		return nil, added.Error("mofang_finance provision: 上游加购失败")
	}

	// 3. 结算：免费商品直接回 1001 + hostid；否则回 hostid + invoiceid 待付。
	// 加购回了这一件在车里的位置（data.i）就只结算它；旧版不回，不带 pos 就是整车结算。
	settle := map[string]any{}
	for k, v := range identity {
		settle[k] = v
	}
	if pos := anyToStr(added.Get("data", "i")); pos != "" {
		settle["pos"] = []any{pos}
	}
	settled, err := c.Call(ctx, http.MethodPost, "cart/settle", settle)
	unlockCart()
	if err != nil {
		return nil, err
	}
	// 注意：不把我们生成的密码当作机器密码写回。老财务商品多半 password.modify=0——
	// 上游会自己生成密码并忽略我们传的；/host/header 也不回密码（3.7.6 实测）。
	// 写一个错的密码比不写更糟，用户端用「重置密码」拿新密码即可。
	hostID := firstListInt(settled.List("data", "hostid"))
	if settled.Status == mfapi.StatusFinancePaid {
		if hostID <= 0 {
			return nil, fmt.Errorf("mofang_finance provision: 上游结算未返回 hostid: %s", string(settled.Body))
		}
		r := result(hostID, 0)
		r.AccessInfo[plugin.AccessUsername] = "root"
		return r, nil
	}
	if !settled.OK() {
		return nil, settled.Error("mofang_finance provision: 上游结算失败")
	}
	invoiceID := settled.Int("data", "invoiceid")
	if hostID <= 0 || invoiceID <= 0 {
		return nil, fmt.Errorf("mofang_finance provision: 上游结算未返回 hostid/invoiceid: %s", string(settled.Body))
	}

	// 4. 余额支付；余额不够试信用额；都不行把账单释放掉并报上游原话
	pay := map[string]any{"invoiceid": invoiceID, "use_credit": 1, "enough": 0}
	for k, v := range identity {
		pay[k] = v
	}
	paid, err := c.Call(ctx, http.MethodPost, "apply_credit", pay)
	if err != nil {
		return nil, err
	}
	if paid.Status != mfapi.StatusFinancePaid {
		limit := map[string]any{"invoiceid": invoiceID, "use_credit_limit": 1, "enough": 0}
		for k, v := range identity {
			limit[k] = v
		}
		cl, err := c.Call(ctx, http.MethodPost, "apply_credit_limit", limit)
		if err != nil {
			return nil, err
		}
		if cl.Status != mfapi.StatusFinancePaid {
			// 释放账单上的余额占用（魔方下游也是这么做的），失败再试一次，不影响报错
			release := map[string]any{"invoiceid": invoiceID, "use_credit": 0}
			if rr, e := c.Call(ctx, http.MethodPost, "apply_credit", release); e != nil || !rr.OK() {
				_, _ = c.Call(ctx, http.MethodPost, "apply_credit", release)
			}
			return nil, paid.Error("mofang_finance provision: 上游余额支付失败（检查上游余额/信用额）")
		}
		paid = cl
	}
	if n := firstListInt(paid.List("data", "hostid")); n > 0 {
		hostID = n
	}
	r := result(hostID, invoiceID)
	r.AccessInfo[plugin.AccessUsername] = "root"
	return r, nil
}

// ---- 主机信息 ----

// hostHeader GET /host/header?host_id= → data.host_data
func (p *mofangFinancePlugin) hostHeader(ctx context.Context, c *mfapi.Client, ext string) (map[string]any, error) {
	if _, err := strconv.ParseInt(ext, 10, 64); err != nil {
		return nil, fmt.Errorf("mofang_finance: 非法的上游主机 id %q", ext)
	}
	r, err := c.Call(ctx, http.MethodGet, "host/header", map[string]any{"host_id": ext})
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 读取上游主机失败")
	}
	hd := r.Map("data", "host_data")
	if hd == nil {
		hd = r.Map("data")
	}
	if hd == nil {
		return nil, fmt.Errorf("mofang_finance: 上游主机响应缺少 data.host_data: %s", string(r.Body))
	}
	// 实例规格在 data.config_options（不在 host_data 里），一并带出去给 Describe 用
	if opts := r.List("data", "config_options"); len(opts) > 0 {
		hd["_config_options"] = opts
	}
	return hd, nil
}

func (p *mofangFinancePlugin) ProvisionProgress(ctx context.Context, ref plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	c, err := p.api()
	if err != nil {
		return false, nil, err
	}
	hd, err := p.hostHeader(ctx, c, ref.ExternalID)
	if err != nil {
		return false, nil, err
	}
	switch status := anyToStr(hd["domainstatus"]); status {
	case "Active":
		info := mfFinanceInfo(hd)
		info.UpstreamExpiry = financeHostExpiry(hd, p.cfg())
		return true, info, nil
	case "Failed":
		return false, nil, errors.New("mofang_finance: 上游开通失败（主机状态 Failed）")
	case "Deleted", "Cancelled", "Terminated":
		return false, nil, fmt.Errorf("mofang_finance: 上游主机已是 %s", status)
	default:
		return false, nil, nil
	}
}

func (p *mofangFinancePlugin) Describe(ctx context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	hd, err := p.hostHeader(ctx, c, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	info := mfFinanceInfo(hd)
	info.UpstreamExpiry = financeHostExpiry(hd, p.cfg())
	if ps := p.powerStateWithRescue(ctx, ref.ExternalID); ps != "" {
		info.PowerStatus = ps // 主机状态是计费状态，开关机另有接口
	}
	return info, nil
}

// powerStateWithRescue 电源态；开着机时再问一下是不是在救援系统里（remoteInfo.rescue，2.6.1 #110 B2），
// 是就报 rescue（前端据此只亮「退出救援」）。关机 / 取不到时不多问。
func (p *mofangFinancePlugin) powerStateWithRescue(ctx context.Context, ext string) string {
	ps := p.powerState(ctx, ext)
	if ps == plugin.PowerOn && p.inRescue(ctx, ext) {
		return plugin.PowerRescue
	}
	return ps
}

// mfFinanceInfo 老财务 host_data → 平台主机快照。魔方 v10 只读它的
// domainstatus / dedicatedip / assignedips / domain；老财务若还给了 username /
// password / os / port（回推报文里有这些字段），顺手也认。
func mfFinanceInfo(hd map[string]any) *plugin.InstanceInfo {
	info := &plugin.InstanceInfo{PowerStatus: plugin.PowerUnknown, Access: map[string]any{}, Raw: map[string]any{}}
	if v := anyToStr(hd["dedicatedip"]); v != "" {
		info.Access[plugin.AccessMainIP] = v
	}
	if extra := splitIPs(hd["assignedips"]); len(extra) > 0 {
		info.Access[plugin.AccessIPs] = extra
	}
	if v := anyToStr(hd["domain"]); v != "" {
		info.Access[plugin.AccessHostname] = v
	}
	if v := anyToStr(hd["username"]); v != "" {
		info.Access[plugin.AccessUsername] = v
	}
	if v := anyToStr(hd["password"]); v != "" {
		info.Access[plugin.AccessPassword] = v
	}
	if v := anyToStr(hd["os"]); v != "" {
		info.OSName = v
	}
	if n := int(anyToFloat(hd["port"])); n > 0 {
		info.Access[plugin.AccessPort] = n
	}
	for k, v := range hd {
		if k != "password" {
			info.Raw[k] = v
		}
	}
	applyFinanceConfigOptions(info, hd["_config_options"])
	return info
}

// applyFinanceConfigOptions 把上游的配置项（data.config_options）翻成平台的规格字段。
//
// 上游给的是展示值：{name:"CPU", name_k:"cpu", sub_name:"8核"}、内存 "8G"、数据盘 "50G"。
// 数字能解出来的填进 CPU/MemoryMB/DiskGB（详情页的规格栏用），整份表也放进 Raw，
// 让「实例规格」能原样列出区域/节点/带宽/IP 数量这些没有对应字段的项。
func applyFinanceConfigOptions(info *plugin.InstanceInfo, raw any) {
	list, _ := raw.([]any)
	if len(list) == 0 {
		return
	}
	specs := map[string]string{}
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		key, name, val := anyToStr(m["name_k"]), anyToStr(m["name"]), anyToStr(m["sub_name"])
		// 快照 / 备份数量 → 实例配额（2.6.1 #110 B1），写进 specs.snapshot_limit / backup_limit。
		// 快照 / 备份这版关着（financeSnapshotsEnabled）时不报：功能没开，别让客户看到「快照额度 2 个」。
		if lk := financeQuotaKey(key, name); lk != "" && financeSnapshotsEnabled {
			if n, ok := financeQuotaValue(m, val); ok {
				if info.SpecLimits == nil {
					info.SpecLimits = map[string]int{}
				}
				info.SpecLimits[lk] = n
			}
		}
		if val == "" {
			continue
		}
		if name == "" {
			name = key
		}
		specs[name] = val
		switch key {
		case "cpu":
			if n := leadingNumber(val); n > 0 {
				info.CPU = int(n)
			}
		case "memory":
			if mb := sizeToMB(val); mb > 0 {
				info.MemoryMB = int(mb)
			}
		case "data_disk_size", "system_disk_size":
			if gb := leadingNumber(val); gb > 0 && info.DiskGB == 0 {
				info.DiskGB = int(gb)
			}
		case "os":
			if info.OSName == "" {
				info.OSName = val
			}
		case "node":
			if info.Node == "" {
				info.Node = val
			}
		}
	}
	if len(specs) > 0 {
		info.Raw["specs"] = specs
	}
	delete(info.Raw, "_config_options")
}

// financeQuotaKey 配置项是不是快照 / 备份数量：认 name_k（snap_num / backup_num，老财务库里「snap_num|快照数量」的机器值），
// 没有 name_k 时按显示名认（含「快照」/「备份」且是数量）。返回平台配额键，不是返回空串。
func financeQuotaKey(nameK, name string) string {
	switch strings.ToLower(strings.TrimSpace(nameK)) {
	case "snap_num", "snapshot_num", "snap", "snapshot":
		return "snapshot_limit"
	case "backup_num", "backup":
		return "backup_limit"
	}
	n := strings.TrimSpace(name)
	switch {
	case strings.Contains(n, "快照") && (strings.Contains(n, "数") || strings.Contains(n, "个")):
		return "snapshot_limit"
	case strings.Contains(n, "备份") && (strings.Contains(n, "数") || strings.Contains(n, "个")):
		return "backup_limit"
	}
	return ""
}

// financeQuotaValue 配额值：数量型给了 qty 用 qty；否则取子项显示名开头的数字（「2个」→2），
// 「无」/「不支持」/「关闭」→0（不开放）。认不出返回 ok=false（不写，按平台默认）。
func financeQuotaValue(m map[string]any, subName string) (int, bool) {
	if q, has := m["qty"]; has && q != nil && strings.TrimSpace(anyToStr(q)) != "" {
		if n := anyToFloat(q); n >= 0 {
			return int(n), true
		}
	}
	s := strings.TrimSpace(subName)
	if i := strings.Index(s, "|"); i >= 0 { // 万一给的是「机器值|显示名」
		s = strings.TrimSpace(s[i+1:])
	}
	switch s {
	case "无", "不支持", "关闭", "否", "none", "None", "0":
		return 0, true
	}
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		return int(leadingNumber(s)), true
	}
	return 0, false
}

// leadingNumber 取字符串开头的数字：「8核」→8、「50G」→50、「30Mbps」→30。
func leadingNumber(s string) float64 {
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || s[end] == '.') {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(s[:end], 64)
	return n
}

// sizeToMB 「8G」→8192、「512M」→512、「1T」→1048576。
func sizeToMB(s string) float64 {
	n := leadingNumber(s)
	if n == 0 {
		return 0
	}
	switch {
	case strings.ContainsAny(s, "Tt"):
		return n * 1024 * 1024
	case strings.ContainsAny(s, "Gg"):
		return n * 1024
	case strings.ContainsAny(s, "Mm"):
		return n
	}
	return n * 1024 // 没带单位按 GB 算（上游内存/磁盘都是 GB 口径）
}

func (p *mofangFinancePlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	hd, err := p.hostHeader(ctx, c, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	metrics := map[string]any{
		"upstream_status":   anyToStr(hd["domainstatus"]),
		"upstream_due_time": anyToStr(hd["nextduedate"]),
	}
	// 电源状态另有接口（主机状态是计费状态，不是开关机）；救援中报 rescue（只进 metrics，不改 Status）
	if ps := p.powerStateWithRescue(ctx, ref.ExternalID); ps != "" {
		metrics["power_status"] = ps
	}
	return &plugin.ResourceStatus{
		Status:         mfHostStatusToResource(anyToStr(hd["domainstatus"])),
		Metrics:        metrics,
		UpstreamExpiry: financeHostExpiry(hd, p.cfg()),
	}, nil
}

// ---- 生命周期 ----

func (p *mofangFinancePlugin) passthrough() bool { return p.cfg()["suspend_passthrough"] == "1" }

// ForwardsSuspend 实现 plugin.SuspendForwarder：没开「暂停透传」时暂停 / 解除暂停不发上游。
func (p *mofangFinancePlugin) ForwardsSuspend() bool { return p.passthrough() }

func (p *mofangFinancePlugin) provisionDefault(ctx context.Context, ext, fn, reason string) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	r, err := c.Call(ctx, http.MethodPost, "provision/default", map[string]any{
		"id": ext, "func": fn, "reason": reason, "is_api": 1,
	})
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("mofang_finance: 上游 " + fn + " 失败")
	}
	return nil
}

func (p *mofangFinancePlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	if !p.passthrough() {
		return nil
	}
	return p.provisionDefault(ctx, ref.ExternalID, "suspend", orDefault(reason, "代理商暂停"))
}

func (p *mofangFinancePlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	if !p.passthrough() {
		return nil
	}
	return p.provisionDefault(ctx, ref.ExternalID, "unsuspend", "代理商恢复")
}

func (p *mofangFinancePlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	hd, err := p.hostHeader(ctx, c, ref.ExternalID)
	if err != nil {
		if strings.Contains(err.Error(), "不存在") {
			return nil
		}
		return err
	}
	if mfHostGone(anyToStr(hd["domainstatus"])) {
		return nil
	}
	r, err := c.Call(ctx, http.MethodPost, "host/cancel", map[string]any{
		"id": ref.ExternalID, "type": "Immediate", "reason": orDefault(reason, "下游退订"),
	})
	if err != nil {
		return err
	}
	if !r.OK() {
		if strings.Contains(r.Msg, "已") {
			return nil
		}
		return r.Error("mofang_finance: 上游退订失败")
	}
	return nil
}

func (p *mofangFinancePlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	return p.ChangePlanWithParams(ctx, ref, newSpecs, nil)
}

// ChangePlanWithParams 实现 plugin.PlanChanger：老财务的升降配是三步（v10 的 mf_finance_common
// 模块就是这么调的）：
//
//	POST upgrade/upgrade_config_post   {hid, configoption{...}}
//	POST upgrade/checkout_config_upgrade {hid}          → data.invoiceid
//	POST apply_credit                 {invoiceid, use_credit:1, enough:1}  → 成功码 1001
func (p *mofangFinancePlugin) ChangePlanWithParams(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any, params map[string]any) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	if strings.TrimSpace(ref.ExternalID) == "" {
		return errors.New("mofang_finance: 实例未记录上游主机 id，无法变配")
	}
	configOpt := parseJSONObject(params["configoption"])
	applySpecMap(configOpt, parseJSONObject(params["spec_map"]), newSpecs)
	if len(configOpt) == 0 {
		return errors.New("mofang_finance: 变配没有可提交的配置项（检查商品参数 spec_map 是否配了本地规格 → 上游配置项的映射）")
	}
	if pid := financePID(params); pid != "" {
		if err := checkFinanceConfigOptions(ctx, c, pid, configOpt); err != nil {
			return err
		}
	}
	r, err := c.Call(ctx, http.MethodPost, "upgrade/upgrade_config_post", map[string]any{
		"hid": ref.ExternalID, "configoption": configOpt,
	})
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("mofang_finance: 上游变配提交失败")
	}
	co, err := c.Call(ctx, http.MethodPost, "upgrade/checkout_config_upgrade", map[string]any{"hid": ref.ExternalID})
	if err != nil {
		return err
	}
	if co.Status == mfapi.StatusFinancePaid {
		return nil // 免费变配，直接完成
	}
	if !co.OK() {
		return co.Error("mofang_finance: 上游变配结算失败")
	}
	invoiceID := co.Int("data", "invoiceid")
	if invoiceID <= 0 {
		// 结算回了 200 却没有账单号：上游没真正接受这次变配（最常见的是该配置项
		// 的「允许升降级」是关的，上游会默默忽略）。当成功返回会让平台以为改好了。
		return fmt.Errorf("mofang_finance: 上游未生成变配账单，变配可能未生效（检查上游商品该配置项是否允许升降级）: %s", string(co.Body))
	}
	paid, err := c.Call(ctx, http.MethodPost, "apply_credit", map[string]any{
		"invoiceid": invoiceID, "use_credit": 1, "enough": 1,
	})
	if err != nil {
		return err
	}
	if paid.Status != mfapi.StatusFinancePaid {
		return paid.Error("mofang_finance: 上游变配账单支付失败（检查上游余额）")
	}
	return nil
}

// Renew 实现 plugin.Renewer（没有商品参数时的入口）。
func (p *mofangFinancePlugin) Renew(ctx context.Context, ref plugin.ResourceRef, billingCycle string, periods int) error {
	return p.RenewWithParams(ctx, ref, billingCycle, periods, nil)
}

// RenewWithParams 实现 plugin.RenewerWithParams：POST /host/renew → 账单 → /apply_credit（成功码 1001）。
// 周期口径与开通完全一致（financeCycle），不再一边按商品参数、一边按本地周期。
func (p *mofangFinancePlugin) RenewWithParams(ctx context.Context, ref plugin.ResourceRef, billingCycle string, periods int, params map[string]any) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	if periods <= 0 {
		periods = 1
	}
	cycle := financeCycle(billingCycle, params)
	if cycle == "" {
		return fmt.Errorf("mofang_finance: 本地周期「%s」无法对应到老财务周期，且商品参数未配置兜底周期", billingCycle)
	}
	return p.renewTimes(ctx, c, ref.ExternalID, cycle, periods)
}

// RenewUntil 实现 plugin.RenewerUntil：先读上游主机的 nextduedate，已经够到本地新到期时间就不续；
// 不够才续，一期一期续、每期重读 nextduedate，够了就停（plugin.RenewOneByOne）。按老财务周期名推算的一期
// （月 / 季 / 半年 / 年 / 两年 / 三年 / 小时 / 天）只用来定容差、估上限，不决定续几期。
//
// nextduedate 两种格式都认：Unix 秒（数字或数字字符串）、日期字符串（"2006-01-02" 或 "2006-01-02 15:04:05"，按接入点配置的上游时区，
// 默认东八区；纯日期按当天 0 点）；
// 都对不上、字段缺失、远得不合理、周期不能按期续（一次性 / 免费 / 试用）、超上限、续了一期到期日没往后走，
// 返回 ErrNeedsManual 转待人工。0 / 空 / "0000-00-00" 表示上游不按到期管，不续。读主机失败返回普通错误，平台退避重试。
func (p *mofangFinancePlugin) RenewUntil(ctx context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	due, exact, err := p.readDue(ctx, c, ref.ExternalID)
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
	if exact {
		// nextduedate 是 Unix 秒（#40 真实站点实测就是这样，带时分秒）：精确到秒、没有时区问题，容差收到 1 小时
		target.Tolerance = plugin.RenewToleranceExact
	}
	cycle := financeCycle(target.BillingCycle, target.Params)
	at := financeCycleStep(due, cycle)
	if at == nil {
		return nil, fmt.Errorf("%w：老财务周期「%s」不能按期续，算不出要续几期", plugin.ErrNeedsManual, cycle)
	}
	// 一期一期续，每期重读到期日（复查第三轮 S-B）：上游怎么算一期（日历 / 固定天数）都不会多续。
	return plugin.RenewOneByOne(ctx, due, target, at,
		func() (time.Time, error) {
			due, _, err := p.readDue(ctx, c, ref.ExternalID)
			return due, err
		},
		func() error { return p.renewTimes(ctx, c, ref.ExternalID, cycle, 1) })
}

// readDue 读上游主机的到期时间（host/header 的 nextduedate）。exact = 是 Unix 秒（精确到秒，见 financeDueDate）。
//
// 老财务的 nextduedate 是 Unix 秒（#40：官方 V10 对接老财务的代码、我们自己的迁移代码都按整数用，真实站点实测也是，
// 带时分秒），没有时区问题，不看接入点的「上游时区」，那一项配错了也不影响续费同步。只有上游万一返回日期字符串时，
// 才按上游时区解析（兼容）。
// 读主机失败返回普通错误（平台退避重试），主机不存在了、字段缺失、格式认不出、（日期字符串时）上游时区配置认不出返回包着
// ErrNeedsManual 的错误；不按到期管返回零值。
func (p *mofangFinancePlugin) readDue(ctx context.Context, c *mfapi.Client, ext string) (due time.Time, exact bool, err error) {
	hd, err := p.hostHeader(ctx, c, ext)
	if err != nil {
		if strings.Contains(err.Error(), "不存在") {
			return time.Time{}, false, fmt.Errorf("%w：上游主机不存在了（%v），没有可续的", plugin.ErrNeedsManual, err)
		}
		return time.Time{}, false, err
	}
	return financeHostDue(hd, p.cfg())
}

// financeHostDue 从 host/header 的 host_data 里取 nextduedate（readDue 和后台「上游到期」共用一套解析，口径见 readDue）。
func financeHostDue(hd map[string]any, cfg map[string]string) (due time.Time, exact bool, err error) {
	raw, has := hd["nextduedate"]
	if !has {
		return time.Time{}, false, fmt.Errorf("%w：上游主机信息里没有 nextduedate，读不到上游到期日，不盲续", plugin.ErrNeedsManual)
	}
	loc := cstZone
	if exact = financeDueIsUnix(raw); !exact {
		if loc, err = upstreamLocOf(cfg); err != nil {
			return time.Time{}, false, err
		}
	}
	due, ok := financeDueDate(raw, loc)
	if !ok {
		return time.Time{}, false, fmt.Errorf("%w：上游 nextduedate 的格式认不出（%v），读不到上游到期日，不盲续", plugin.ErrNeedsManual, raw)
	}
	return due, exact, nil
}

// financeHostExpiry host_data 里顺带的上游到期时间（给后台「上游到期」列记）；取不出返回 nil（平台保留上一次读到的）。
func financeHostExpiry(hd map[string]any, cfg map[string]string) *plugin.UpstreamExpiry {
	due, _, err := financeHostDue(hd, cfg)
	if err != nil {
		return nil
	}
	return plugin.NewUpstreamExpiry(due)
}

// financeDueIsUnix nextduedate 是不是 Unix 秒（数字，或数字组成的字符串）。
func financeDueIsUnix(raw any) bool {
	switch v := raw.(type) {
	case float64:
		return v >= 0
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return err == nil && n >= 0
	}
	return false
}

// financeCycleStep 老财务周期一期多长；不能按期续的（一次性 / 免费 / 试用 / 认不出）返回 nil。
func financeCycleStep(from time.Time, cycle string) func(int) time.Time {
	months := map[string]int{"monthly": 1, "quarterly": 3, "semiannually": 6, "annually": 12, "biennially": 24, "triennially": 36}
	if m, ok := months[cycle]; ok {
		return plugin.MonthsStep(from, m)
	}
	switch cycle {
	case "hour":
		return plugin.DurationStep(from, time.Hour)
	case "day":
		return func(n int) time.Time { return from.AddDate(0, 0, n) }
	}
	return nil
}

// cstZone 东八区：老财务、通用上游接入点没配「上游时区」时，不带时区的时间按它解析（见 upstream_tz.go）。
var cstZone = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

// financeDueDate 解析老财务的 nextduedate：Unix 秒（数字 / 数字字符串）或日期字符串（按 loc，即接入点配置的上游时区）。
//
// 老财务实际给的是 Unix 秒（#40 真实站点实测，带时分秒），不受 loc 影响，续费同步按 1 小时容差比
// （plugin.RenewToleranceExact）。日期字符串是兼容写法：纯日期（"2006-01-02"）按当天 0 点算——那是上游最早可能停机
// 的时刻，读数只会偏早、不会偏晚，只给日期少掉的那不到一天由 24 小时的 plugin.RenewTolerance 吸收（复查 N1）；不按
// 当天结束算，两处都放宽会叠在一起（复查第三轮 S-A）。loc 要是上游服务器真实的时区，按错的时区算 0 点就不是
// 「最早可能停机的时刻」了（复查第四轮 N-2）。
// 0、空、"0000-00-00" 返回零值（不按到期管）；第二个返回值 false 表示格式认不出。
func financeDueDate(raw any, loc *time.Location) (time.Time, bool) {
	switch v := raw.(type) {
	case nil:
		return time.Time{}, true
	case float64:
		if v < 0 {
			return time.Time{}, false
		}
		if v == 0 {
			return time.Time{}, true
		}
		return time.Unix(int64(v), 0), true
	case string:
		s := strings.TrimSpace(v)
		if s == "" || s == "0" || strings.HasPrefix(s, "0000-00-00") {
			return time.Time{}, true
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			if n < 0 {
				return time.Time{}, false
			}
			return time.Unix(n, 0), true
		}
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc); err == nil {
			return t, true
		}
		if t, ok := dateOnly(s, loc); ok {
			return t, true
		}
	}
	return time.Time{}, false
}

// dateOnly 纯日期 "2006-01-02" 按 loc 的当天 0 点算（见 financeDueDate）。
func dateOnly(s string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", s, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// renewTimes 在上游续 n 期：POST /host/renew → 账单 → /apply_credit（成功码 1001），逐期做。
func (p *mofangFinancePlugin) renewTimes(ctx context.Context, c *mfapi.Client, ext, cycle string, periods int) error {
	for i := 0; i < periods; i++ {
		r, err := c.Call(ctx, http.MethodPost, "host/renew", map[string]any{"billingcycles": cycle, "hostid": ext})
		if err != nil {
			return err
		}
		if r.Status == mfapi.StatusFinancePaid {
			continue // 免费续费直接完成
		}
		if !r.OK() {
			return r.Error("mofang_finance: 上游续费失败")
		}
		invoiceID := r.Int("data", "invoiceid")
		if invoiceID <= 0 {
			return fmt.Errorf("mofang_finance: 上游续费未返回 invoiceid: %s", string(r.Body))
		}
		paid, err := c.Call(ctx, http.MethodPost, "apply_credit", map[string]any{"invoiceid": invoiceID, "use_credit": 1})
		if err != nil {
			return err
		}
		if paid.Status != mfapi.StatusFinancePaid {
			return paid.Error("mofang_finance: 上游续费支付失败（检查上游余额）")
		}
	}
	return nil
}

// ---- 商品参数动态选项 ----

func (p *mofangFinancePlugin) Options(ctx context.Context, field string, params map[string]string) ([]plugin.Option, error) {
	if field != "upstream_pid" {
		return nil, fmt.Errorf("mofang_finance: 字段 %s 不支持远程选项", field)
	}
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	r, err := c.CallNoAuth(ctx, http.MethodGet, "api/product/list", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 读取上游商品目录失败")
	}
	var out []plugin.Option
	for _, it := range r.List("data", "list") {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := anyToStr(m["id"])
		if id == "" {
			continue
		}
		label := anyToStr(m["name"])
		if t := anyToStr(m["type"]); t != "" {
			label += " [" + t + "]"
		}
		out = append(out, plugin.Option{Value: id, Label: label})
	}
	return out, nil
}

// financeCycle 开通/续费提交给老财务的周期：本地周期能对上老财务词汇就用本地的，
// 对不上才退回商品参数 billingcycle。
//
// 以前是反过来的——商品参数（必填、默认 monthly）永远优先，客户在本站买年付，
// 上游只买一个月，30 天后被上游停机。
func financeCycle(local string, params map[string]any) string {
	lc := mfCycleFromLocal(local)
	for _, o := range mfFinanceCycles {
		if o.Value == lc {
			return lc
		}
	}
	return strings.ToLower(strings.TrimSpace(anyToStr(params["billingcycle"])))
}

// financeProbeAdopts 探针（cart/clear）回 200 + hostid 时，能不能直接认领这台主机。
//
// 魔方 v10 对接老财务的分支看 `paid` 标志：paid 才认领，否则重新加购。老版本老财务
// 不回这个字段，只能按"有 hostid 就认"——两种都兼容：给了 paid 就按它判，没给照旧。
func financeProbeAdopts(probe *mfapi.Response) bool {
	if probe == nil {
		return false
	}
	if _, has := probe.Raw["paid"]; has {
		return probe.Bool("paid")
	}
	return true
}

func init() { plugin.Register(&mofangFinancePlugin{}) }
