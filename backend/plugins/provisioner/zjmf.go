package provisioner

// zjmfPlugin 从「魔方业务管理系统 v10」上游进货（进货侧）。
//
// 我们在上游是一个普通客户：用上游用户端「API」里创建的密钥 token 登录换 JWT，
// 然后照魔方自己的下游代码（ResModuleLogic::createAccount 的 default 分支）
// 走一遍购物流程：
//
//	DELETE /console/v1/cart  (带 downstream_* 身份，兼作幂等探针)
//	POST   /console/v1/cart  (product_id + config_options + self_defined_field)
//	POST   /console/v1/cart/settle → order_id / amount / host_ids[0]
//	POST   /console/v1/pay {id, gateway=credit}
//
// ExternalID = 上游 host id（十进制整数）。上游开通是异步的（Pending → Active），
// 返回 provisioning 交给平台轮询 ProvisionProgress。
//
// 计费独立：本地欠费停机默认不通知上游（上游按自己的周期向我们收钱，停不停下游
// 客户的机是我们自己的事）；接入点开了「暂停透传」才转发。续费实现 plugin.Renewer，
// 否则上游那份到期照样被停。
//
// 协议出处：docs 里的 zjmf-supplier-protocol（按 ZJMF-CBAP 10.4.6 源码逐条核过）。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

type zjmfPlugin struct {
	cfgOverride map[string]string
	mu          sync.Mutex
	client      *mfapi.Client
	// known 本进程内已开通的 downstream_token → 上游主机 id。
	// 幂等探针只会说「订单已开通」不会说是哪台；进程内先查这里，跨进程靠上游主机备注（见 recoverHost）。
	known map[string]int64
	// modByProduct / modByHost 上游商品 id / 上游主机 id → 承接模块名（mf_cloud / mf_dcim / idcsmart_common）。
	// 由 GET api/v1/product/{id}/resource 探出来，进程内缓存；见 moduleFor。
	modByProduct map[string]string
	modByHost    map[string]string
}

// zjmfNoteTag 写进上游主机「用户备注」里的标记，跨进程找回主机用。
func zjmfNoteTag(instanceNo string) string { return "smart:" + instanceNo }

func (*zjmfPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "zjmf",
		Type:        plugin.TypeProvisioner,
		Title:       "魔方业务系统(v10)上游",
		Version:     "1.0.9",
		Description: "从一套魔方业务管理系统 v10 进货转售：客户下单后自动在上游下单+余额支付+开通，续费/退订同步上游。计费与上游独立",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "上游地址", Type: plugin.FieldText, Required: true, Help: "上游站点根地址，如 https://v10.example.com（下游对上游的路径固定为 /api/v1/auth 与 /console/v1/*）"},
			{Key: "username", Label: "上游客户账号", Type: plugin.FieldText, Required: true, Help: "我们在上游注册的客户登录名（邮箱或手机号）"},
			{Key: "api_token", Label: "API 密钥 token", Type: plugin.FieldPassword, Required: true, Secret: true, Help: "在上游用户端「API」里创建密钥得到的 token（不是登录密码）"},
			{Key: "downstream_url", Label: "本站回推地址", Type: plugin.FieldText, Help: "填 https://本站域名/zjmf/downstream（本站在这里接收上游的状态回推，收到后立即拉取主机信息）；留空则不回推，靠平台定时轮询与「拉取信息」"},
			{Key: "suspend_passthrough", Label: "暂停透传", Type: plugin.FieldSelect, Default: "0",
				Options: []plugin.Option{{Value: "0", Label: "不透传（默认，计费独立）"}, {Value: "1", Label: "透传（本地停机时上游同步暂停）"}},
				Help:    "上游按自己的周期向我们计费，通常不需要跟着本地欠费停机"},
		},
		ProductParamSchema: []plugin.ConfigField{
			{Key: "upstream_product_id", Label: "上游商品", Type: plugin.FieldSelect, Required: true, Remote: true, Help: "从上游商品目录选择（GET /api/v1/product）"},
			{Key: "upstream_module", Label: "上游承接模块", Type: plugin.FieldSelect, Default: "auto",
				Options: []plugin.Option{{Value: "auto", Label: "自动识别（默认）"}, {Value: "mf_cloud", Label: "魔方云 mf_cloud"}, {Value: "mf_dcim", Label: "物理机 mf_dcim"}, {Value: "idcsmart_common", Label: "通用产品 idcsmart_common"}},
				Help:    "决定下单配置项、机器操作与变配走哪套上游接口。自动识别按上游商品的 resource 接口判断，识别不了按魔方云处理"},
			{Key: "config_options", Label: "固定配置项(JSON)", Type: plugin.FieldTextarea,
				Help: `随下单提交的固定 config_options（客户选的规格按 spec_map 并入）。计费周期不用填：按客户在本站选的周期自动匹配上游周期（魔方云自动补 duration_id 与 network_type，通用产品自动补 cycle）。示例：{"data_center_id":"1","line_id":"2"}`},
			{Key: "spec_map", Label: "规格映射(JSON)", Type: plugin.FieldTextarea,
				Help: `本地规格 code → 上游 config_options 键。客户选的规格按此并入配置项，示例：{"cpu":"cpu","memory_gb":"memory","os":"image_id"}`},
			{Key: "self_defined_field", Label: "自定义字段(JSON)", Type: plugin.FieldTextarea,
				Help: `上游商品的自定义字段值，键是上游字段 id：{"3":"备注"}`},
			{Key: "renew_cycle", Label: "续费周期名", Type: plugin.FieldText,
				Help: "可选。续费时固定提交给上游的周期名（如 月付）。留空按客户续费的本地周期与上游价目表的时长自动匹配，匹配不到会报错而不是续错周期"},
		},
	}
}

// WithConfig 实现 plugin.Configurable：绑定接入点配置的独立副本（自带 JWT 缓存）。
func (*zjmfPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &zjmfPlugin{cfgOverride: cfg}
}

func (p *zjmfPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("zjmf")
}

func (p *zjmfPlugin) api() (*mfapi.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		return p.client, nil
	}
	cfg := p.cfg()
	if cfg["base_url"] == "" || cfg["username"] == "" || cfg["api_token"] == "" {
		return nil, errors.New("zjmf: 上游地址/客户账号/API 密钥未配置")
	}
	p.client = &mfapi.Client{
		Kind:     mfapi.KindV10,
		BaseURL:  cfg["base_url"],
		Username: cfg["username"],
		Password: cfg["api_token"],
	}
	return p.client, nil
}

// ---- 开通 ----

func (p *zjmfPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	upProduct := extraInt(req.Extra, "upstream_product_id")
	if upProduct <= 0 {
		return nil, errors.New("zjmf provision: 商品未配置 上游商品")
	}
	cfgOpts := parseJSONObject(req.Extra["config_options"])
	applySpecMap(cfgOpts, parseJSONObject(req.Extra["spec_map"]), req.Specs)
	mod := p.moduleFor(ctx, req.Extra, "")
	p.fillDiskTypes(ctx, c, mod, upProduct, cfgOpts)
	if err := p.applyCycle(ctx, c, mod, upProduct, cfgOpts, req); err != nil {
		return nil, err
	}
	sdf := parseJSONObject(req.Extra["self_defined_field"])
	mergeCustomFields(sdf, req.Extra["custom_fields"]) // 下单时填的自定义字段转发给上游
	ds := newDownstreamIdentity(p.cfg(), p.cfg()["api_token"], req)
	identity := map[string]any{
		"downstream_url":       ds.URL,
		"downstream_token":     ds.Token,
		"downstream_host_id":   ds.HostID,
		"downstream_client_id": ds.ClientID,
	}

	// 上游一个账号只有一个购物车：从清空到结算返回，一次只能有一单（见 upstream_cart_lock.go）
	unlockCart, err := lockUpstreamCart(ctx, p.cfg()["base_url"], p.cfg()["username"])
	if err != nil {
		return nil, err
	}
	defer unlockCart()

	// 1. 清购物车 + 幂等探针：上游按 downstream_token + host_id 认出「这台已经下过单」
	probe, err := c.Call(ctx, http.MethodDelete, "console/v1/cart", identity)
	if err != nil {
		return nil, err
	}
	if !probe.OK() || probe.Int("data", "order_id") > 0 {
		unlockCart() // 后面不碰购物车了
	}
	if !probe.OK() {
		// 典型原话：「订单已开通,请勿重新开通」——上一次开通其实成功了，只是结果没落回来。
		// 上游不说是哪台，自己找：进程内记录 → 上游主机备注里的实例编号。
		if hostID := p.recoverHost(ctx, c, ds.Token, req.InstanceNo); hostID > 0 {
			return &plugin.ProvisionResult{ExternalID: strconv.FormatInt(hostID, 10), Status: "provisioning",
				AccessInfo: map[string]any{accessDownstreamHostID: ds.HostID}}, nil
		}
		return nil, probe.Error("zjmf provision: 上游拒绝重新开通且无法定位已开通的主机，请人工核对")
	}
	if orderID := probe.Int("data", "order_id"); orderID > 0 {
		// 上一次结算成功但支付没完成：上游还留着未付订单，直接付它，不要再下一单
		res, err := p.payExistingOrder(ctx, c, orderID)
		if err == nil {
			p.remember(ds.Token, res.ExternalID)
			res.AccessInfo[accessDownstreamHostID] = ds.HostID
		}
		return res, err
	}

	// 2. 加购
	cartForm := map[string]any{"product_id": upProduct, "qty": 1, "config_options": cfgOpts}
	if len(sdf) > 0 {
		cartForm["self_defined_field"] = sdf
	}
	added, err := c.Call(ctx, http.MethodPost, "console/v1/cart", cartForm)
	if err != nil {
		return nil, err
	}
	if !added.OK() {
		return nil, added.Error("zjmf provision: 上游加购失败")
	}

	// 3. 结算：上游建订单 + 主机（Unpaid），host_ids[0] 就是我们的 ExternalID
	settleForm := map[string]any{"positions": []any{0}}
	for k, v := range identity {
		settleForm[k] = v
	}
	settled, err := c.Call(ctx, http.MethodPost, "console/v1/cart/settle", settleForm)
	unlockCart()
	if err != nil {
		return nil, err
	}
	if !settled.OK() {
		return nil, settled.Error("zjmf provision: 上游结算失败")
	}
	orderID := settled.Int("data", "order_id")
	hostID := firstListInt(settled.List("data", "host_ids"))
	if hostID <= 0 {
		return nil, fmt.Errorf("zjmf provision: 上游结算未返回 host_ids: %s", string(settled.Body))
	}
	p.remember(ds.Token, strconv.FormatInt(hostID, 10))
	// 把本地实例编号写进上游主机备注：支付/落库中途挂掉后，重试能凭它认回这台（尽力而为）
	_, _ = c.Call(ctx, http.MethodPut, "console/v1/host/"+strconv.FormatInt(hostID, 10)+"/notes",
		map[string]any{"notes": zjmfNoteTag(req.InstanceNo)})

	// 4. 余额支付（金额 0 的上游已直接进开通）
	if mfapi.ToFloat(settled.Get("data", "amount")) > 0 {
		if err := p.payOrder(ctx, c, orderID); err != nil {
			return nil, err
		}
	}
	return &plugin.ProvisionResult{
		ExternalID: strconv.FormatInt(hostID, 10),
		AccessInfo: map[string]any{"upstream_order_id": orderID, accessDownstreamHostID: ds.HostID},
		Status:     "provisioning",
	}, nil
}

// applyCycle 把客户在本站选的计费周期翻成上游下单要的周期字段。
//
// 这是以前缺的一步：config_options 只有商品参数里手填的固定项，`req.BillingCycle`
// 根本没用上——魔方云商品缺 duration_id 直接「duration_not_found」，运营手填一个
// duration_id 绕过去之后，本地卖年付上游也只买一个月。
//
//   - 魔方云/物理机（mf_cloud / mf_dcim）：`duration_id`。优先商品参数里显式写的；
//     其次跟随上游导入时记在计价方案上的 upstream_cycle_id（核心层放进 req.Extra）；
//     最后调 `product/{pid}/re<模块>/duration` 按时长匹配。三者都没有就报错，
//     绝不默默买默认周期。另外 4.2 起下单校验 network_type 必填，没给补 normal。
//   - 通用产品（idcsmart_common）：`cycle`，直接用魔方词汇（monthly / quarterly …）。
func (p *zjmfPlugin) applyCycle(ctx context.Context, c *mfapi.Client, mod string, pid int, cfg map[string]any, req plugin.ProvisionRequest) error {
	local := mfCycleFromLocal(req.BillingCycle)
	if !isVMModule(mod) {
		if strings.TrimSpace(anyToStr(cfg["cycle"])) == "" && local != "" {
			cfg["cycle"] = local
		}
		return nil
	}
	if strings.TrimSpace(anyToStr(cfg["network_type"])) == "" {
		cfg["network_type"] = "normal"
	}
	if strings.TrimSpace(anyToStr(cfg["duration_id"])) != "" {
		return nil
	}
	if v := strings.TrimSpace(anyToStr(req.Extra["upstream_cycle_id"])); v != "" {
		cfg["duration_id"] = v
		return nil
	}
	if local == "" {
		return errors.New("zjmf provision: 实例没有计费周期，无法匹配上游周期")
	}
	id, names, err := p.matchDuration(ctx, c, mod, strconv.Itoa(pid), cfg, local)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("zjmf provision: 本地周期「%s」在上游商品里没有对应的计费周期（上游可选：%s）；请在商品参数 config_options 里指定 duration_id，或在上游给商品加这个周期",
			req.BillingCycle, strings.Join(names, "、"))
	}
	cfg["duration_id"] = id
	return nil
}

// fillDiskTypes 下单前按容量给系统盘 / 数据盘补上上游的磁盘类型（见 diskOptions.fill）。
// 要多读一次下单页；读不到不拦下单，交给上游报它自己的错。
func (p *zjmfPlugin) fillDiskTypes(ctx context.Context, c *mfapi.Client, mod string, pid int, cfg map[string]any) {
	if !isVMModule(mod) {
		return
	}
	_, sys := cfg["system_disk"]
	_, data := cfg["data_disk"]
	if !sys && !data {
		return
	}
	page, err := c.Call(ctx, http.MethodGet, "console/v1/product/"+strconv.Itoa(pid)+"/re"+mod+"/order_page", map[string]any{"is_downstream": 1})
	if err != nil || !page.OK() {
		return
	}
	diskOptionsOf(page).fill(cfg)
}

// matchDuration 调上游周期列表，按时长（月数 / 秒数）找出与本地周期对应的 duration_id。
// 返回匹配到的 id（没有则空）与上游全部周期名（报错时给运营看）。
func (p *zjmfPlugin) matchDuration(ctx context.Context, c *mfapi.Client, mod, pid string, cfg map[string]any, local string) (string, []string, error) {
	form := withDownstream(cloneConfig(cfg))
	delete(form, "duration_id")
	r, err := c.Call(ctx, http.MethodPost, "console/v1/product/"+pid+"/re"+mod+"/duration", form)
	if err != nil {
		return "", nil, err
	}
	if !r.OK() {
		return "", nil, r.Error("zjmf: 读取上游计费周期失败")
	}
	wantMonths, wantSecs := mfCycleMonths(local), mfCycleSeconds(local)
	var names []string
	for _, dAny := range r.List("data") {
		d, _ := dAny.(map[string]any)
		id := anyToStr(d["id"])
		if id == "" {
			continue
		}
		name := firstNonEmptyStr(anyToStr(d["name_show"]), anyToStr(d["name"]), id)
		names = append(names, name)
		num := int(anyToFloat(d["num"]))
		months, secs := 0, int64(0)
		switch strings.ToLower(anyToStr(d["unit"])) {
		case "month":
			months, secs = num, int64(num)*30*86400
		case "year":
			months, secs = num*12, int64(num)*365*86400
		case "day":
			secs = int64(num) * 86400
		case "hour":
			secs = int64(num) * 3600
		}
		if (wantMonths > 0 && months == wantMonths) || (wantMonths == 0 && mfSecondsClose(secs, wantSecs)) {
			return id, names, nil
		}
	}
	return "", names, nil
}

func (p *zjmfPlugin) payOrder(ctx context.Context, c *mfapi.Client, orderID int64) error {
	paid, err := c.Call(ctx, http.MethodPost, "console/v1/pay", map[string]any{"id": orderID, "gateway": "credit"})
	if err != nil {
		return err
	}
	if !paid.OK() {
		return paid.Error("zjmf: 上游余额支付失败（检查上游余额）")
	}
	if code := paid.Str("code"); code != "" && code != "Paid" {
		return fmt.Errorf("zjmf: 上游余额支付未完成: code=%s", code)
	}
	return nil
}

func (p *zjmfPlugin) remember(token, ext string) {
	id, _ := strconv.ParseInt(ext, 10, 64)
	if id <= 0 {
		return
	}
	p.mu.Lock()
	if p.known == nil {
		p.known = map[string]int64{}
	}
	p.known[token] = id
	p.mu.Unlock()
}

// recoverHost 上游说「已开通」时找回那台主机：先看进程内记录，再翻上游主机列表
// 按备注里的实例编号匹配（最多翻 5 页，每页 100）。
func (p *zjmfPlugin) recoverHost(ctx context.Context, c *mfapi.Client, token, instanceNo string) int64 {
	p.mu.Lock()
	id := p.known[token]
	p.mu.Unlock()
	if id > 0 {
		return id
	}
	tag := zjmfNoteTag(instanceNo)
	for page := 1; page <= 5; page++ {
		r, err := c.Call(ctx, http.MethodGet, "console/v1/host", map[string]any{"page": page, "limit": 100})
		if err != nil || !r.OK() {
			return 0
		}
		list := r.List("data", "list")
		for _, it := range list {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if strings.TrimSpace(anyToStr(m["client_notes"])) == tag && !mfHostGone(anyToStr(m["status"])) {
				if hid := int64(anyToFloat(m["id"])); hid > 0 {
					p.remember(token, strconv.FormatInt(hid, 10))
					return hid
				}
			}
		}
		if len(list) < 100 {
			break
		}
	}
	return 0
}

// payExistingOrder 探针发现上游有未付订单：从订单明细里取主机 id，付掉即可。
func (p *zjmfPlugin) payExistingOrder(ctx context.Context, c *mfapi.Client, orderID int64) (*plugin.ProvisionResult, error) {
	od, err := c.Call(ctx, http.MethodGet, "console/v1/order/"+strconv.FormatInt(orderID, 10), nil)
	if err != nil {
		return nil, err
	}
	if !od.OK() {
		return nil, od.Error("zjmf provision: 读取上游未付订单失败")
	}
	var hostID int64
	for _, it := range od.List("data", "items") {
		if m, ok := it.(map[string]any); ok {
			if n := int64(anyToFloat(m["host_id"])); n > 0 {
				hostID = n
				break
			}
		}
	}
	if hostID <= 0 {
		return nil, fmt.Errorf("zjmf provision: 上游订单 %d 没有主机明细", orderID)
	}
	if od.Str("data", "status") != "Paid" {
		if err := p.payOrder(ctx, c, orderID); err != nil {
			return nil, err
		}
	}
	return &plugin.ProvisionResult{
		ExternalID: strconv.FormatInt(hostID, 10),
		AccessInfo: map[string]any{"upstream_order_id": orderID},
		Status:     "provisioning",
	}, nil
}

// ---- 主机信息 ----

// hostDetail GET /console/v1/host/{id} → data.host
func (p *zjmfPlugin) hostDetail(ctx context.Context, c *mfapi.Client, ext string) (map[string]any, error) {
	if _, err := strconv.ParseInt(ext, 10, 64); err != nil {
		return nil, fmt.Errorf("zjmf: 非法的上游主机 id %q", ext)
	}
	r, err := c.Call(ctx, http.MethodGet, "console/v1/host/"+ext, nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 读取上游主机失败")
	}
	h := r.Map("data", "host")
	if h == nil {
		h = r.Map("data")
	}
	if h == nil {
		return nil, fmt.Errorf("zjmf: 上游主机响应缺少 data.host: %s", string(r.Body))
	}
	return h, nil
}

func (p *zjmfPlugin) ProvisionProgress(ctx context.Context, ref plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	c, err := p.api()
	if err != nil {
		return false, nil, err
	}
	h, err := p.hostDetail(ctx, c, ref.ExternalID)
	if err != nil {
		return false, nil, err
	}
	switch status := anyToStr(h["status"]); status {
	case "Active":
		info, _ := p.describe(ctx, c, ref.ExternalID, h)
		return true, info, nil
	case "Failed":
		return false, nil, errors.New("zjmf: 上游开通失败（上游主机状态 Failed）")
	case "Deleted", "Cancelled":
		return false, nil, fmt.Errorf("zjmf: 上游主机已被%s", map[string]string{"Deleted": "删除", "Cancelled": "取消"}[status])
	default: // Pending / Unpaid：继续等
		return false, nil, nil
	}
}

func (p *zjmfPlugin) Describe(ctx context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	h, err := p.hostDetail(ctx, c, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	info, err := p.describe(ctx, c, ref.ExternalID, h)
	if err != nil || info == nil {
		return info, err
	}
	// 主机的 status 是计费状态（Active/Suspended/…），开关机另有接口
	if ps := p.powerState(ctx, ref.ExternalID); ps != "" {
		info.PowerStatus = ps
	}
	return info, nil
}

// describe 汇总 host 详情 + /ip + （若是魔方云商品）mf_cloud 详情里的密码/电源态。
func (p *zjmfPlugin) describe(ctx context.Context, c *mfapi.Client, ext string, h map[string]any) (*plugin.InstanceInfo, error) {
	info := &plugin.InstanceInfo{
		PowerStatus:    plugin.PowerUnknown,
		Access:         map[string]any{},
		Raw:            map[string]any{"host": h},
		UpstreamExpiry: v10HostExpiry(h),
	}
	if name := anyToStr(h["name"]); name != "" {
		info.Access[plugin.AccessHostname] = name
	}
	if ip, err := c.Call(ctx, http.MethodGet, "console/v1/host/"+ext+"/ip", nil); err == nil && ip.OK() {
		if v := ip.Str("data", "dedicate_ip"); v != "" {
			info.Access[plugin.AccessMainIP] = v
		}
		if extra := splitIPs(ip.Get("data", "assign_ip")); len(extra) > 0 {
			info.Access[plugin.AccessIPs] = extra
		}
		info.Raw["ip"] = ip.Map("data")
	}
	// 云主机/物理机商品：机器信息（登录、配置、电源态）在**承接模块的 reserver 路径**下，
	// `console/v1/re<模块>/{hid}`。早先写的是 `console/v1/mf_cloud/{hid}`——那是上游自己
	// 后台的页面路由，返回的是 HTML，于是密码/系统/规格一直是空的（实测）。
	// 通用产品没有这个接口，返回非 200 或空壳，忽略即可。
	mod := p.moduleFor(ctx, nil, ext)
	if !isVMModule(mod) {
		return info, nil // 通用产品没有机器详情接口
	}
	if mf, err := c.Call(ctx, http.MethodGet, "console/v1/re"+mod+"/"+ext, nil); err == nil && mf.OK() {
		d := mf.Map("data")
		ip, _ := d["ip"].(string)
		pw, _ := d["password"].(string)
		power, _ := d["power_status"].(string)
		if ip == "" && pw == "" && power == "" {
			return info, nil // 空壳：不是魔方云商品
		}
		if ip != "" && info.Access[plugin.AccessMainIP] == nil {
			info.Access[plugin.AccessMainIP] = ip
		}
		if pw != "" {
			info.Access[plugin.AccessPassword] = pw
			user, _ := d["username"].(string)
			info.Access[plugin.AccessUsername] = orDefault(user, "root")
		}
		if power != "" {
			info.PowerStatus = mfPowerStatus(power)
		}
		if img, ok := d["image"].(map[string]any); ok {
			info.OSName = anyToStr(img["name"])
		}
		info.CPU = int(anyToFloat(d["cpu"]))
		// 上游内存/系统盘按 GB 给
		info.MemoryMB = int(anyToFloat(d["memory"]) * 1024)
		info.DiskGB = int(anyToFloat(firstNonNil(d["system_disk"], d["system_disk_size"])))
		if n := anyToFloat(d["port"]); n > 0 {
			info.Access[plugin.AccessPort] = int(n)
		}
		// 「实例规格」用得上：上游给的配置一并留下（区域/线路/带宽/数据盘…）
		// 嵌套对象要拆开取字段：直接 anyToStr 一个 map 得到的是 Go 的
		// "map[count:0 total_size:0]"，会原样出现在客户的实例页上。
		specs := map[string]string{}
		for _, k := range []string{"cpu", "memory", "bw", "ip_num", "ipv6_num", "backup_num", "snap_num", "gpu"} {
			if v := anyToStr(d[k]); v != "" && v != "0" {
				specs[k] = v
			}
		}
		// system_disk 可能是数字，也可能是 {size, type}
		switch sd := d["system_disk"].(type) {
		case map[string]any:
			if v := anyToStr(sd["size"]); v != "" && v != "0" {
				specs["system_disk"] = v
			}
		default:
			if v := anyToStr(firstNonNil(d["system_disk"], d["system_disk_size"])); v != "" && v != "0" {
				specs["system_disk"] = v
			}
		}
		if dd, ok := d["data_disk"].(map[string]any); ok {
			if n := anyToFloat(dd["count"]); n > 0 {
				specs["data_disk"] = anyToStr(dd["total_size"])
			}
		} else if v := anyToStr(d["data_disk"]); v != "" && v != "0" {
			specs["data_disk"] = v
		}
		if line, ok := d["line"].(map[string]any); ok {
			if n := anyToStr(line["name"]); n != "" {
				specs["line"] = n
			}
		} else if v := anyToStr(d["line"]); v != "" {
			specs["line"] = v
		}
		if img, ok := d["image"].(map[string]any); ok {
			if n := anyToStr(img["name"]); n != "" {
				specs["image"] = n
			}
		} else if v := anyToStr(d["image"]); v != "" {
			specs["image"] = v
		}
		if len(specs) > 0 {
			info.Raw["specs"] = specs
		}
		// 密码不进 Raw（Raw 会原样展示）
		delete(d, "password")
		info.Raw["mf_cloud"] = d
	}
	return info, nil
}

// mfPowerStatus 魔方云 power_status → 平台电源态。
func mfPowerStatus(v string) string {
	switch strings.ToLower(v) {
	case "on", "running":
		return plugin.PowerOn
	case "off", "stopped", "shutdown":
		return plugin.PowerOff
	case "paused", "suspended":
		return plugin.PowerPaused
	case "rescue":
		return plugin.PowerRescue
	case "fault", "unknown", "":
		return plugin.PowerUnknown
	}
	return plugin.PowerOperating
}

func (p *zjmfPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	h, err := p.hostDetail(ctx, c, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	return &plugin.ResourceStatus{
		Status: mfHostStatusToResource(anyToStr(h["status"])),
		Metrics: map[string]any{
			"upstream_status":   anyToStr(h["status"]),
			"upstream_due_time": mfEpoch(h["due_time"]),
		},
		UpstreamExpiry: v10HostExpiry(h),
	}, nil
}

// ---- 生命周期 ----

func (p *zjmfPlugin) passthrough() bool { return p.cfg()["suspend_passthrough"] == "1" }

// ForwardsSuspend 实现 plugin.SuspendForwarder：没开「暂停透传」时暂停 / 解除暂停不发上游。
func (p *zjmfPlugin) ForwardsSuspend() bool { return p.passthrough() }

func (p *zjmfPlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	if !p.passthrough() {
		return nil
	}
	c, err := p.api()
	if err != nil {
		return err
	}
	r, err := c.Call(ctx, http.MethodPost, "console/v1/host/"+ref.ExternalID+"/module/suspend",
		map[string]any{"suspend_type": "downstream", "suspend_reason": orDefault(reason, "代理商暂停")})
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("zjmf: 上游暂停失败")
	}
	return nil
}

func (p *zjmfPlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	if !p.passthrough() {
		return nil
	}
	c, err := p.api()
	if err != nil {
		return err
	}
	r, err := c.Call(ctx, http.MethodPost, "console/v1/host/"+ref.ExternalID+"/module/unsuspend", nil)
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("zjmf: 上游恢复失败")
	}
	return nil
}

// Terminate 魔方的「退订」是一张退款申请（idcsmart_refund 插件路径），上游 cron 才真正删机。
// 已退订/已取消的主机幂等成功。
func (p *zjmfPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	h, err := p.hostDetail(ctx, c, ref.ExternalID)
	if err != nil {
		if strings.Contains(err.Error(), "不存在") || strings.Contains(strings.ToLower(err.Error()), "not exist") {
			return nil
		}
		return err
	}
	if mfHostGone(anyToStr(h["status"])) {
		return nil
	}
	r, err := c.Call(ctx, http.MethodPost, "console/v1/refund", map[string]any{
		"host_id":        ref.ExternalID,
		"suspend_reason": orDefault(reason, "下游退订"),
		"type":           "Immediate",
	})
	if err != nil {
		return err
	}
	if !r.OK() {
		// 已有退款申请在途也算成功：目的（上游停止计费并删机）已经在路上。
		// 只认退款插件自己的原话（「产品已申请停用,不可再次申请」及英文版），
		// 不再见"已"字就当成功——"余额已冻结"之类的拒绝会被吞掉。
		if zjmfRefundAlreadyFiled(r.Msg) {
			return nil
		}
		return r.Error("zjmf: 上游退订失败")
	}
	return nil
}

// zjmfRefundAlreadyFiled 退款插件对重复申请的拒绝原话。
func zjmfRefundAlreadyFiled(msg string) bool {
	m := strings.ToLower(strings.TrimSpace(msg))
	for _, k := range []string{"已申请", "不可再次", "已提交", "already applied", "already exist", "has been applied"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

func (p *zjmfPlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	return p.ChangePlanWithParams(ctx, ref, newSpecs, nil)
}

// ChangePlanWithParams 实现 plugin.PlanChanger：把新规格翻成上游配置项，走上游的升降配下单 →
// 余额抵扣 → 支付。
//
// 上游按承接模块分成几套路径（10.7.1 的 reserver 模块源码），**参数形态也不一样**：
//
//	idcsmart_common → POST console/v1/reidcsmart_common/host/{hid}/upgrade_config
//	                  {configoption: {配置项id: 子项id}, cascade_configoption: {}}
//	mf_cloud        → POST console/v1/remf_cloud/{hid}/common_config/order   顶层 {cpu, memory, bw, flow}
//	mf_dcim         → POST console/v1/remf_dcim/{hid}/common_config/order    同上
//
// 三者都回 data.id（升级订单），随后 POST console/v1/credit{id,use:1} → console/v1/pay{id,gateway:credit}。
// 魔方云的磁盘、镜像、IP 数各有专属接口（buy_disk / resize_disk / image/order / ip），
// 本实现只覆盖「常规配置」(common_config)：映射出来的键里有它们不管的项就明确报错，
// 不能把改了 CPU 没改盘当成功。
func (p *zjmfPlugin) ChangePlanWithParams(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any, params map[string]any) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	if strings.TrimSpace(ref.ExternalID) == "" {
		return errors.New("zjmf: 实例未记录上游主机 id，无法变配")
	}
	configOpt := parseJSONObject(params["config_options"])
	// 固定配置项里的周期/网络类型/选址是下单用的，变配接口不认
	for _, k := range []string{"duration_id", "network_type", "data_center_id", "line_id", "cycle"} {
		delete(configOpt, k)
	}
	mapped := map[string]any{}
	applySpecMap(mapped, parseJSONObject(params["spec_map"]), newSpecs)
	for k, v := range mapped {
		configOpt[k] = v
	}
	if len(mapped) == 0 {
		return errors.New("zjmf: 变配没有可提交的配置项（检查商品参数 spec_map 是否配了本地规格 → 上游配置项的映射）")
	}
	module := p.moduleFor(ctx, params, ref.ExternalID)
	var path string
	var body map[string]any
	switch module {
	case "idcsmart_common":
		path = "console/v1/reidcsmart_common/host/" + ref.ExternalID + "/upgrade_config"
		body = map[string]any{"configoption": configOpt, "cascade_configoption": map[string]any{}}
	case "mf_cloud", "mf_dcim":
		path = "console/v1/re" + module + "/" + ref.ExternalID + "/common_config/order"
		body = map[string]any{}
		var unsupported []string
		for k, v := range mapped {
			switch k {
			case "cpu", "memory", "bw", "flow", "gpu_num":
				body[k] = v
			default:
				unsupported = append(unsupported, k)
			}
		}
		if len(unsupported) > 0 {
			sort.Strings(unsupported)
			return fmt.Errorf("zjmf: 上游 %s 的自动变配只支持 CPU/内存/带宽/流量，本次还改了 %s——这些要在上游后台手动变配", module, strings.Join(unsupported, "、"))
		}
		if len(body) == 0 {
			return errors.New("zjmf: 变配没有可提交的配置项（CPU/内存/带宽都没变）")
		}
	default:
		return fmt.Errorf("zjmf: 不支持的上游模块 %q，无法自动变配（可在商品参数 upstream_module 指定 idcsmart_common/mf_cloud/mf_dcim）", module)
	}
	r, err := c.Call(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("zjmf: 上游变配下单失败")
	}
	orderID := r.Int("data", "id")
	if orderID <= 0 {
		// 同 mofang_finance：没有升级订单就说明上游没接受这次变配，不能当成功
		return fmt.Errorf("zjmf: 上游未生成变配订单，变配可能未生效（检查上游商品该配置项是否允许升降级）: %s", string(r.Body))
	}
	cr, err := c.Call(ctx, http.MethodPost, "console/v1/credit", map[string]any{"id": orderID, "use": 1})
	if err != nil {
		return err
	}
	// 上游余额不足会回 400 + data.no_credit，仍然继续尝试支付（可能有信用额）
	if !cr.OK() && !cr.Bool("data", "no_credit") {
		return cr.Error("zjmf: 上游变配订单抵扣余额失败")
	}
	return p.payOrder(ctx, c, orderID)
}

// Renew 实现 plugin.Renewer（没有商品参数时的入口）。
func (p *zjmfPlugin) Renew(ctx context.Context, ref plugin.ResourceRef, billingCycle string, periods int) error {
	return p.RenewWithParams(ctx, ref, billingCycle, periods, nil)
}

// RenewWithParams 实现 plugin.RenewerWithParams：GET 价目表选周期 → POST renew → Unpaid 时 credit → pay。
// periods 个周期逐次续（上游一次只续一个周期）。
func (p *zjmfPlugin) RenewWithParams(ctx context.Context, ref plugin.ResourceRef, billingCycle string, periods int, params map[string]any) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	if periods <= 0 {
		periods = 1
	}
	cycleName, err := p.renewCycleName(ctx, c, ref.ExternalID, billingCycle, params)
	if err != nil {
		return err
	}
	return p.renewTimes(ctx, c, ref.ExternalID, cycleName, periods)
}

// RenewUntil 实现 plugin.RenewerUntil：先读上游主机的 due_time，已经够到本地新到期时间就不续；
// 不够才续，一期一期续、每期重读 due_time，够了就停（plugin.RenewOneByOne）。续费价目里这个周期的 duration
// 秒数只用来定容差、估上限，不决定续几期：它是按上游当前到期时间的日历算的下一期长度（续一个月 = 到期日加一个
// 自然月，和本地 AddDate 的月底规则一样），上游机器过期或暂停后续费从当前时间起算（#40 调研，开源 V10 10.4.6 源码）。
//
// 读主机详情失败（网络 / 鉴权 / 主机不存在）返回普通错误，平台退避重试；due_time 缺失或认不出、
// 价目里这个周期没有时长、到期日远得不合理、超上限、续了一期到期日没往后走，返回 ErrNeedsManual 转待人工；
// due_time=0 表示上游不按到期管，不续。
func (p *zjmfPlugin) RenewUntil(ctx context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	due, err := p.readDue(ctx, c, ref.ExternalID)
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
	cycleName, secs, err := p.renewCycle(ctx, c, ref.ExternalID, target.BillingCycle, target.Params)
	if err != nil {
		return nil, err
	}
	if secs <= 0 {
		return nil, fmt.Errorf("%w：上游续费价目里周期「%s」没有时长，算不出要续几期", plugin.ErrNeedsManual, cycleName)
	}
	// due_time 是 Unix 秒：精确到秒、没有时区问题，容差收到 1 小时（见 plugin.RenewToleranceExact）
	target.Tolerance = plugin.RenewToleranceExact
	// 一期一期续，每期重读到期日（复查第三轮 S-B）：价目里的时长按上游当前到期时间的日历算，只是下一期的长度，
	// 往后几期月底天数会变（过期或暂停后上游还从当前时间起算），按它推算一口气续 n 期可能多续；它只用来定容差、估上限。
	return plugin.RenewOneByOne(ctx, due, target, plugin.DurationStep(due, time.Duration(secs)*time.Second),
		func() (time.Time, error) { return p.readDue(ctx, c, ref.ExternalID) },
		func() error { return p.renewTimes(ctx, c, ref.ExternalID, cycleName, 1) })
}

// readDue 读上游主机的到期时间（主机详情的 due_time）。读详情失败返回普通错误（平台退避重试）；
// 字段缺失、格式认不出返回包着 ErrNeedsManual 的错误；0 = 不按到期管，返回零值。
func (p *zjmfPlugin) readDue(ctx context.Context, c *mfapi.Client, ext string) (time.Time, error) {
	h, err := p.hostDetail(ctx, c, ext)
	if err != nil {
		return time.Time{}, err
	}
	return v10HostDue(h)
}

// v10HostDue 从主机详情里取 due_time（readDue 和后台「上游到期」共用一套解析）：字段缺失、认不出返回包着
// ErrNeedsManual 的错误；0 = 不按到期管，返回零值。
func v10HostDue(h map[string]any) (time.Time, error) {
	raw, has := h["due_time"]
	if !has {
		return time.Time{}, fmt.Errorf("%w：上游主机详情里没有 due_time（上游接口版本不一样？），读不到上游到期日，不盲续", plugin.ErrNeedsManual)
	}
	due, ok := v10DueTime(raw)
	if !ok {
		return time.Time{}, fmt.Errorf("%w：上游 due_time 认不出（%v），读不到上游到期日，不盲续", plugin.ErrNeedsManual, raw)
	}
	return due, nil
}

// v10HostExpiry 主机详情里顺带的上游到期时间（给后台「上游到期」列记）；取不出返回 nil（平台保留上一次读到的）。
func v10HostExpiry(h map[string]any) *plugin.UpstreamExpiry {
	due, err := v10HostDue(h)
	if err != nil {
		return nil
	}
	return plugin.NewUpstreamExpiry(due)
}

// v10DueTime 解析 v10 主机详情的 due_time（Unix 秒，数字或数字字符串）；0 表示不按到期管（返回零值）。
func v10DueTime(raw any) (time.Time, bool) {
	var secs int64
	switch v := raw.(type) {
	case float64:
		secs = int64(v)
	case int64:
		secs = v
	case int:
		secs = int64(v)
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return time.Time{}, true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return time.Time{}, false
		}
		secs = n
	case nil:
		return time.Time{}, true
	default:
		return time.Time{}, false
	}
	if secs < 0 {
		return time.Time{}, false
	}
	if secs == 0 {
		return time.Time{}, true
	}
	return time.Unix(secs, 0), true
}

// renewTimes 在上游续 n 期：POST renew → Unpaid 时 credit → pay，逐期做。
func (p *zjmfPlugin) renewTimes(ctx context.Context, c *mfapi.Client, ext, cycleName string, periods int) error {
	for i := 0; i < periods; i++ {
		r, err := c.Call(ctx, http.MethodPost, "console/v1/host/"+ext+"/renew", map[string]any{"billing_cycle": cycleName})
		if err != nil {
			return err
		}
		if !r.OK() {
			return r.Error("zjmf: 上游续费失败")
		}
		if r.Str("code") == "Unpaid" {
			orderID := r.Int("data", "id")
			if orderID <= 0 {
				return fmt.Errorf("zjmf: 上游续费订单未付且未返回订单 id: %s", string(r.Body))
			}
			cr, err := c.Call(ctx, http.MethodPost, "console/v1/credit", map[string]any{"id": orderID, "use": 1})
			if err != nil {
				return err
			}
			if !cr.OK() {
				return cr.Error("zjmf: 上游续费抵扣余额失败")
			}
			if err := p.payOrder(ctx, c, orderID); err != nil {
				return err
			}
		}
	}
	return nil
}

// renewCycle 同 renewCycleName，另外返回这个周期一期多长（秒，取自续费价目的 duration；查不到为 0）。
// 商品参数 / 接入点配置里指定了 renew_cycle 时也要读一次价目拿时长。
func (p *zjmfPlugin) renewCycle(ctx context.Context, c *mfapi.Client, ext, local string, params map[string]any) (string, int64, error) {
	name, err := p.renewCycleName(ctx, c, ext, local, params)
	if err != nil {
		return "", 0, err
	}
	page, err := c.Call(ctx, http.MethodGet, "console/v1/host/"+ext+"/renew", nil)
	if err != nil {
		return "", 0, err
	}
	if !page.OK() {
		return "", 0, page.Error("zjmf: 读取上游续费价目失败")
	}
	for _, it := range page.List("data", "host") {
		if m, ok := it.(map[string]any); ok && anyToStr(m["billing_cycle"]) == name {
			return name, int64(anyToFloat(m["duration"])), nil
		}
	}
	return name, 0, nil
}

// renewCycleName 上游续费要的是它自己的周期名（月付 / 1个月 / 包年 …都是运营自定义的）。
//
// 优先商品参数 / 接入点配置里的 renew_cycle；否则读价目表，按**时长**（每项都带
// duration 秒数）匹配本地周期；时长对不上再按魔方标准中文名兜底。匹配不到就报错——
// 以前是静默沿用主机当前周期：客户续了一年，上游只多了一个月，等于白扔一年差价。
func (p *zjmfPlugin) renewCycleName(ctx context.Context, c *mfapi.Client, ext, local string, params map[string]any) (string, error) {
	if v := strings.TrimSpace(anyToStr(params["renew_cycle"])); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(p.cfg()["renew_cycle"]); v != "" {
		return v, nil
	}
	page, err := c.Call(ctx, http.MethodGet, "console/v1/host/"+ext+"/renew", nil)
	if err != nil {
		return "", err
	}
	if !page.OK() {
		return "", page.Error("zjmf: 读取上游续费价目失败")
	}
	wantSecs := mfCycleSeconds(local)
	wantName := mfCycleNames[mfCycleFromLocal(local)]
	type item struct {
		name string
		secs int64
	}
	var items []item
	for _, it := range page.List("data", "host") {
		if m, ok := it.(map[string]any); ok {
			if n := anyToStr(m["billing_cycle"]); n != "" {
				items = append(items, item{name: n, secs: int64(anyToFloat(m["duration"]))})
			}
		}
	}
	for _, it := range items {
		if mfSecondsClose(it.secs, wantSecs) {
			return it.name, nil
		}
	}
	for _, it := range items {
		if wantName != "" && it.name == wantName {
			return it.name, nil
		}
	}
	names := make([]string, 0, len(items))
	for _, it := range items {
		names = append(names, it.name)
	}
	if len(names) == 0 {
		return "", errors.New("zjmf: 上游没有可用的续费周期")
	}
	return "", fmt.Errorf("zjmf: 本地周期「%s」在上游续费价目里没有对应项（上游可选：%s）；请在商品参数 renew_cycle 指定上游周期名，或在上游给商品加这个周期", local, strings.Join(names, "、"))
}

// ---- 商品参数动态选项 ----

func (p *zjmfPlugin) Options(ctx context.Context, field string, params map[string]string) ([]plugin.Option, error) {
	if field != "upstream_product_id" {
		return nil, fmt.Errorf("zjmf: 字段 %s 不支持远程选项", field)
	}
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	r, err := c.CallNoAuth(ctx, http.MethodGet, "api/v1/product", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 读取上游商品目录失败")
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
		if price := anyToStr(m["price"]); price != "" {
			label += " (" + price
			if cycle := anyToStr(m["cycle"]); cycle != "" {
				label += "/" + cycle
			}
			label += ")"
		}
		out = append(out, plugin.Option{Value: id, Label: label})
	}
	return out, nil
}

// mfEpoch 魔方的时间是 Unix 秒；转成字符串便于展示。
func mfEpoch(v any) string {
	n := int64(anyToFloat(v))
	if n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func init() { plugin.Register(&zjmfPlugin{}) }

// ProvisionRetrySafe 实现 plugin.RetrySafety（2.6.3.1 R2h）：开通第一步清购物车兼做幂等探针，上游按下游身份
// （downstream_token + host_id）认出「这台已经下过单」：已开通的找回机器（找不回直接报错要人工核对，不再下单），
// 上次结算了没付的直接付那张订单，都不会再下一单。
func (*zjmfPlugin) ProvisionRetrySafe() bool { return true }

// ChangePlanRetrySafe 实现 plugin.RetrySafety：变配是在上游下升降配单再余额支付，再做一遍就是再下一张、再付一次，不能。
func (*zjmfPlugin) ChangePlanRetrySafe() bool { return false }

// firstNonNil 取第一个非空值（上游不同版本字段名不一样时兜底）。
func firstNonNil(vs ...any) any {
	for _, v := range vs {
		if v != nil {
			if s, ok := v.(string); ok && s == "" {
				continue
			}
			return v
		}
	}
	return nil
}
