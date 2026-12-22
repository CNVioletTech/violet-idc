// Package provisioner 收敛资源开通器插件。
package provisioner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// mofangPlugin 魔方云（星外/魔方云管系统）provisioner。
//
// 认证：POST {base}/v1/login 取 access-token（约一天有效），后续请求头
// access-token: <token>。base 需含文档要求的二级目录前缀。
// 主要接口：创建 POST v1/clouds；暂停 v1/clouds/:id/suspend；解除 v1/clouds/:id/unsuspend；
// 删除 DELETE v1/clouds/:id；状态 GET v1/clouds/:id/status；变配 PUT v1/clouds/:id。
// 电源 / VNC / 快照 / 备份 / 重装 / IP 列表见 mofang_vmextras.go，
// 全部对照智简魔方官方 mf_cloud 模块（IdcsmartCloud.php v3.3.8）的调用方式。
type mofangPlugin struct {
	mu       sync.Mutex
	token    string
	tokenExp time.Time
	// cfgOverride 接入点绑定配置（WithConfig 注入）；空则用全局插件配置
	cfgOverride map[string]string
}

// WithConfig 实现 plugin.Configurable：返回绑定接入点配置的独立副本
// （自带独立 token 缓存——每个魔方云接入点各自登录换票）。
func (*mofangPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &mofangPlugin{cfgOverride: cfg}
}

func (*mofangPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "mofang",
		Type:        plugin.TypeProvisioner,
		Title:       "魔方云",
		Version:     "1.0.1",
		Description: "对接魔方云管系统：支付成功后创建云主机，支持暂停/恢复/删除/变配/查状态",
		// 渠道级：连接凭据（全平台一份）
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "接口地址", Type: plugin.FieldText, Required: true, Help: "含二级目录前缀，如 https://cloud.example.com/AbCd1234"},
			{Key: "username", Label: "登录账号", Type: plugin.FieldText, Required: true},
			{Key: "password", Label: "登录密码", Type: plugin.FieldPassword, Required: true, Secret: true},
			{Key: "access_token", Label: "固定 access-token（可选）", Type: plugin.FieldPassword, Secret: true, Help: "填了就不用账号密码登录，直接用这个 token 调接口（APIDOC 页面 URL 里的 token 就是）"},
			{Key: "per_customer", Label: "按客户归属开通", Type: plugin.FieldSwitch, Default: "false",
				Help: "开启后每个客户在魔方云对应一个用户（用户名取客户邮箱，其次手机号），实例开在该用户名下，客户可从实例页一键登录魔方云面板；关闭则统一开在管理员名下"},
			{Key: "customer_panel_url", Label: "客户面板地址", Type: plugin.FieldText,
				Help: "魔方云客户端面板地址，留空按接口地址推导为 https://<域名>/user/；一键登录会在其后拼 ?token="},
			{Key: "spec_cpu_key", Label: "CPU 规格字段名", Type: plugin.FieldText, Default: "cpu", Help: "本地商品规格里表示 CPU 核数的键"},
			{Key: "spec_mem_key", Label: "内存规格字段名", Type: plugin.FieldText, Default: "memory_gb", Help: "本地规格里表示内存(GB)的键，转 MB 传给魔方云"},
			{Key: "spec_disk_key", Label: "系统盘规格字段名", Type: plugin.FieldText, Default: "system_disk", Help: "本地规格里表示系统盘(GB)的键；缺省按魔方云商品默认"},
			{Key: "spec_bw_key", Label: "带宽规格字段名", Type: plugin.FieldText, Default: "bw", Help: "本地规格里表示带宽(Mbps)的键；缺省按魔方云商品默认"},
		},
		// 商品级：每个商品只配 区域 + 节点（动态下拉，选项从魔方云实时拉取）。
		// 镜像不在商品里勾选——选好区域+节点后用「同步镜像」把该节点全部镜像入库，
		// 客户下单时再选系统（os 由客户选择传入，不写死在商品上）。
		ProductParamSchema: []plugin.ConfigField{
			{Key: "region", Label: "区域", Type: plugin.FieldSelect, Remote: true, Placement: plugin.PlacementZone, Help: "魔方云区域(area)"},
			{Key: "node", Label: "节点", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"region"}, Placement: plugin.PlacementZone, Help: "所选区域下的节点；选好后点“同步镜像”导入该节点镜像"},
			// 以下是商品级默认值：客户规格里没给对应键时用这里的值（规格优先）
			{Key: "network_type", Label: "网络类型", Type: plugin.FieldSelect, Default: "normal", Options: []plugin.Option{{Value: "normal", Label: "经典网络"}, {Value: "vpc", Label: "VPC 专有网络"}}, Help: "轻量/Hyper-V/拨号只支持经典网络"},
			{Key: "system_disk_size", Label: "系统盘(GB)", Type: plugin.FieldNumber, Help: "规格里没有 system_disk 时用；留空按魔方云商品默认"},
			{Key: "data_disk_size", Label: "数据盘(GB)", Type: plugin.FieldNumber, Help: "规格里没有 data_disk 时用；留空不挂数据盘"},
			{Key: "in_bw", Label: "进带宽(Mbps)", Type: plugin.FieldNumber, Help: "规格里没有 bw 时用；留空按魔方云商品默认"},
			{Key: "out_bw", Label: "出带宽(Mbps)", Type: plugin.FieldNumber, Help: "规格里没有 bw 时用；留空按魔方云商品默认"},
			{Key: "ip_num", Label: "IP 数量", Type: plugin.FieldNumber, Default: "1", Help: "规格里没有 ip_num 时用"},
			{Key: "snap_num", Label: "快照数量上限", Type: plugin.FieldNumber, Help: "0=不限，-1=不允许，留空按魔方云默认"},
			{Key: "backup_num", Label: "备份数量上限", Type: plugin.FieldNumber, Help: "0=不限，-1=不允许，留空按魔方云默认"},
			{Key: "hostname_prefix", Label: "主机名前缀", Type: plugin.FieldText, Help: "魔方云里的主机名 = 前缀 + 实例编号（客户下单时填了主机名则用客户的）"},
			{Key: "client", Label: "魔方云归属用户 ID", Type: plugin.FieldNumber, Default: "1", Help: "创建出来的实例在魔方云里挂在哪个用户名下，默认 1=管理员"},
		},
		// 客户下单时可填（并入 specs 进 ProvisionRequest.Specs）
		CustomerParamSchema: []plugin.ConfigField{
			{Key: "hostname", Label: "主机名", Type: plugin.FieldText, Help: "留空按实例编号自动生成"},
			{Key: "password", Label: "系统密码", Type: plugin.FieldPassword, Help: "留空自动生成，开通后在实例详情查看；6-64 位，须同时含大小写字母和数字，不能以 / 开头，符号只能用 ~!@#$&*()_-+=|{}[];:<>?,./"},
		},
	}
}

func (p *mofangPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("mofang")
}

// mofangTransport 魔方云请求用的传输层；nil = netguard.PluginTransport()（拨号阶段拦内网地址）。只给测试换成进程内的假上游（不起 TCP 端口）。
var mofangTransport http.RoundTripper

// httpDo 带鉴权的请求；method/path 相对 base_url。
//
// 用登录拿到的令牌、上游回 401 时：清掉缓存的令牌，重登一次再重放这个请求；重放后还是 401 就报「账号或密码错」。
// 令牌会在 12 小时缓存期内失效（别处用同一账号新登录把它顶掉、上游重启清了缓存、上游有效期比 12 小时短……），
// 不重登的话开通、电源、状态、VNC 会一直 401 到缓存过期。做法和官方 mf_cloud 模块（IdcsmartCloud.php 遇 401 强制重登重试）、
// 本仓库的 mfapi（client.go 遇 401/405 重登重放）一致。401 是上游在处理请求之前就拒绝的，重放创建类请求不会重复建机器。
// 配了固定 access_token 的不登录，保持现状：401 原样交给调用方，由人工换令牌。
func (p *mofangPlugin) httpDo(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	cfg := p.cfg()
	base := strings.TrimRight(cfg["base_url"], "/")
	if base == "" {
		return nil, 0, errors.New("mofang: base_url 未配置")
	}
	token, err := p.ensureToken(ctx)
	if err != nil {
		return nil, 0, err
	}
	data, status, err := p.rawDo(ctx, base, method, path, body, token)
	if err != nil || status != http.StatusUnauthorized || strings.TrimSpace(cfg["access_token"]) != "" {
		return data, status, err
	}
	hlog.CtxWarnf(ctx, "mofang %s %s: 登录令牌被上游拒绝（http 401），重新登录后重放一次", method, path)
	p.dropToken(token)
	if token, err = p.ensureToken(ctx); err != nil {
		return nil, 0, err
	}
	data, status, err = p.rawDo(ctx, base, method, path, body, token)
	if err == nil && status == http.StatusUnauthorized {
		return data, status, fmt.Errorf("mofang %s %s: 上游鉴权失败（账号或密码错误），重新登录后仍是 http 401", method, path)
	}
	return data, status, err
}

// dropToken 作废缓存的登录令牌（只在缓存的还是这一个时才清：并发请求里别的已经重登过的，不要再把新令牌清掉）。
func (p *mofangPlugin) dropToken(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token == token {
		p.token, p.tokenExp = "", time.Time{}
	}
}

func (p *mofangPlugin) rawDo(ctx context.Context, base, method, path string, body any, token string) ([]byte, int, error) {
	var rdr io.Reader
	if body != nil {
		raw, _ := sonic.Marshal(body)
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/"+strings.TrimLeft(path, "/"), rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("access-token", token)
	}
	// 不跟随重定向：请求带着渠道凭据，跟随 302 会把凭据发到重定向目标去
	transport := mofangTransport
	if transport == nil {
		transport = netguard.PluginTransport()
	}
	resp, err := (&http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: httpx.NoRedirect,
		Transport:     transport,
	}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	return data, resp.StatusCode, nil
}

// ensureToken 复用未过期 token，否则登录换取。
func (p *mofangPlugin) ensureToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.tokenExp) {
		return p.token, nil
	}
	cfg := p.cfg()
	// 直接给 access-token 的部署（魔方云 APIDOC 页面上就带一个长期 token）：
	// 不走登录，也没有过期时间——401 时 httpDo 原样交给调用方报错（不重登），由人工换 token。
	if tok := strings.TrimSpace(cfg["access_token"]); tok != "" {
		return tok, nil
	}
	base := strings.TrimRight(cfg["base_url"], "/")
	data, status, err := p.rawDo(ctx, base, http.MethodPost, "v1/login",
		map[string]string{"username": cfg["username"], "password": cfg["password"]}, "")
	if err != nil {
		return "", fmt.Errorf("mofang login: %w", err)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("mofang login failed: http %d %s", status, truncate(data))
	}
	// 魔方云登录直接返回裸 JSON 字符串 token（如 "abc..."）；
	// 兼容个别版本用对象包裹的情况。
	var tok string
	if err := sonic.Unmarshal(data, &tok); err != nil || tok == "" {
		var lr struct {
			AccessToken string `json:"access-token"`
			Token       string `json:"token"`
			Data        struct {
				AccessToken string `json:"access-token"`
				Token       string `json:"token"`
			} `json:"data"`
		}
		_ = sonic.Unmarshal(data, &lr)
		tok = firstNonBlank(lr.AccessToken, lr.Token, lr.Data.AccessToken, lr.Data.Token)
	}
	if tok == "" {
		return "", fmt.Errorf("mofang login: 未返回 access-token: %s", truncate(data))
	}
	p.token = tok
	p.tokenExp = time.Now().Add(12 * time.Hour) // 文档称约一天，保守取 12h
	return tok, nil
}

func (p *mofangPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	cfg := p.cfg()
	cpuKey := orDefault(cfg["spec_cpu_key"], "cpu")
	memKey := orDefault(cfg["spec_mem_key"], "memory_gb")

	// 规格优先；商品把配置写死（不建规格）时从开通参数取
	cpu := specInt(req.Specs, cpuKey)
	if cpu <= 0 {
		cpu = extraInt(req.Extra, cpuKey)
	}
	memGB := specInt(req.Specs, memKey)
	if memGB <= 0 {
		memGB = extraInt(req.Extra, memKey)
	}
	if cpu <= 0 || memGB <= 0 {
		return nil, fmt.Errorf("mofang provision: 规格缺 %s/%s (cpu=%d mem=%d)", cpuKey, memKey, cpu, memGB)
	}
	// 开通参数（os/region/node/...）来自商品级 provision_params（经 req.Extra 传入）。
	//
	// 请求体对照官方 mf_cloud 模块 HostLinkModel::create() 组装的 $post：
	//   cpu / memory(MB) / os / hostname / node / area
	//   rootpass + password_type=0（明文初始密码；=1 是 ssh_key 模式，本插件不用）
	//   port（Linux 22 / Windows 3389）、num=1（创建台数）、network_type（normal|vpc）
	//   system_disk / data_disk / bw / flow / ip_num / line / snap_num / backup_num 按配置透传
	// 初始密码由平台生成，创建后再拉一次详情取 mainip 等信息，一起回写 access_info。
	pp := req.Extra
	// 密码：客户下单时填了就用客户的（校验魔方云的字符规则），否则生成
	password := mofangPassword()
	if v := strings.TrimSpace(anyToStr(req.Specs["password"])); v != "" {
		if err := validateMofangPassword(v); err != nil {
			return nil, fmt.Errorf("mofang provision: 客户填写的密码不合规: %w", err)
		}
		password = v
	}
	// 主机名：客户填了用客户的；否则 前缀 + 实例编号
	hostname := strings.TrimSpace(anyToStr(req.Specs["hostname"]))
	if hostname == "" {
		hostname = strings.TrimSpace(anyToStr(pp["hostname_prefix"])) + req.InstanceNo
	}
	// 字段名以 APIDOC（v1/clouds POST）为准，与官方 PHP 模块一致：
	//   cpu / memory(MB) / os / hostname / rootpass / ip_num / in_bw / out_bw
	//   system_disk_size / data_disk_size / node / area / network_type / num / client
	//   traffic_quota（流量限额）/ snap_num / backup_num
	body := map[string]any{
		"cpu":          cpu,
		"memory":       memGB * 1024, // GB → MB
		"os":           extraInt(pp, "os"),
		"hostname":     hostname,
		"rootpass":     password,
		"num":          1,
		"network_type": mofangNetworkType(orDefault(anyToStr(req.Specs["network_type"]), anyToStr(pp["network_type"]))),
		"client":       orDefaultInt(extraInt(pp, "client"), 1), // 魔方云侧的归属用户，默认 1=管理员
	}
	// 按客户归属开通：实例开在客户自己的魔方云用户名下（没有就先建）。
	// 查/建失败直接报错而不是悄悄退回管理员名下——那样实例会"消失"在客户面板里，
	// 排查时还以为开通成功了。
	if uid, err := p.customerClientID(ctx, req.TenantID); err != nil {
		return nil, err
	} else if uid > 0 {
		body["client"] = uid
	}
	if body["os"] == 0 {
		return nil, fmt.Errorf("mofang provision: 商品未配置操作系统ID(os)")
	}
	if n := extraInt(pp, "node"); n > 0 {
		body["node"] = n
	}
	if r := extraInt(pp, "region"); r > 0 {
		body["area"] = r
	}
	// 规格里可选的容量/带宽/流量/IP 数：本地规格键名可在插件配置里改，
	// 没配就用与魔方云同名的键。0 或缺失一律不传，让魔方云按商品默认值走。
	for _, m := range []struct{ cfgKey, def, remote string }{
		{"spec_disk_key", "system_disk", "system_disk_size"},
		{"spec_data_disk_key", "data_disk", "data_disk_size"},
		{"spec_bw_key", "bw", "bw"},
		{"spec_flow_key", "flow", "traffic_quota"},
		{"spec_ip_key", "ip_num", "ip_num"},
	} {
		key := orDefault(cfg[m.cfgKey], m.def)
		v := specInt(req.Specs, key)
		if v <= 0 {
			// 商品级默认值：既认规格同名键（system_disk），也认魔方云字段名（system_disk_size）
			v = extraInt(pp, m.def)
		}
		if v <= 0 && m.remote != "bw" {
			v = extraInt(pp, m.remote)
		}
		if m.remote == "bw" {
			in, out := v, v // 平台的带宽是对称的；魔方云分进出，商品级可分别给
			if x := extraInt(pp, "in_bw"); v <= 0 && x > 0 {
				in = x
			}
			if x := extraInt(pp, "out_bw"); v <= 0 && x > 0 {
				out = x
			}
			if in > 0 {
				body["in_bw"] = in
			}
			if out > 0 {
				body["out_bw"] = out
			}
			continue
		}
		if v > 0 {
			body[m.remote] = v
		}
	}
	if _, ok := body["ip_num"]; !ok {
		body["ip_num"] = 1 // 文档：ip_num 与 ipaddress 必须传其一
	}
	for _, k := range []string{"snap_num", "backup_num", "vpc", "vpc_name", "vpc_ips", "ssh_key", "store", "node_group", "ip_group"} {
		if v, ok := pp[k]; ok && anyToStr(v) != "" && anyToStr(v) != "0" {
			body[k] = v
		}
	}
	// 客户规格优先于商品级：快照/备份数量（-1=不允许，0=不限，正数=上限，与魔方云同义）
	for _, k := range []string{"snap_num", "backup_num"} {
		if v, ok := req.Specs[k]; ok && anyToStr(v) != "" {
			body[k] = specInt(req.Specs, k)
		}
	}
	// 盘性能档位（1 普通 / 2 SSD / 3 NVMe）→ 魔方云的读写限速 + IOPS；1 档不传，按节点默认
	for _, d := range []struct{ spec, prefix string }{{"system_disk_perf", "system"}, {"data_disk_perf", "data"}} {
		lvl := specInt(req.Specs, d.spec)
		if lvl == 0 {
			lvl = extraInt(pp, d.spec)
		}
		if lim, ok := mofangDiskPerfLevels[lvl]; ok && lim.mbps > 0 {
			body[d.prefix+"_read_bytes_sec"] = lim.mbps
			body[d.prefix+"_write_bytes_sec"] = lim.mbps
			body[d.prefix+"_read_iops_sec"] = lim.iops
			body[d.prefix+"_write_iops_sec"] = lim.iops
		}
	}

	data, status, err := p.httpDo(ctx, http.MethodPost, "v1/clouds", body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang create failed: http %d %s", status, truncate(data))
	}
	// 响应结构随版本不同，尽量兼容取 id/主IP
	// 文档：响应 {num, id: int|array, taskid(仅建 1 台), security_group(v2.3.0+)}
	var obj map[string]any
	_ = sonic.Unmarshal(data, &obj)
	if d, ok := obj["data"].(map[string]any); ok { // 个别版本外层再套一层 data
		obj = d
	}
	id := int64(anyToFloat(obj["id"]))
	if id == 0 {
		if arr, ok := obj["id"].([]any); ok && len(arr) > 0 {
			id = int64(anyToFloat(arr[0]))
		}
	}
	if id == 0 {
		id = int64(anyToFloat(obj["cloud_id"]))
	}
	if id == 0 {
		return nil, fmt.Errorf("mofang create: 响应里没有实例 id: %s", truncate(data))
	}
	extID := strconv.FormatInt(id, 10)
	access := map[string]any{
		"taskid":   int64(anyToFloat(obj["taskid"])),
		"password": password, // 以 pass/secret/... 为名的字段平台会加密落库
		"port":     22,
		"username": "root",
	}
	if sg := int64(anyToFloat(obj["security_group"])); sg > 0 {
		access["security_group"] = sg
	}
	// 创建是异步的，主 IP / 系统账号要从详情里补：官方模块创建后也立刻 cloudDetail。
	// 拉不到不算失败——实例已经建出来了，信息晚一点由 /status 对账补齐。
	if detail := p.detail(ctx, extID); detail != nil {
		if ip := anyToStr(firstNonEmpty(detail, "mainip", "main_ip")); ip != "" {
			access["mainip"] = ip
		}
		if u := anyToStr(detail["osuser"]); u != "" {
			access["username"] = u
		}
		if pw := anyToStr(detail["rootpassword"]); pw != "" {
			access["password"] = pw
		}
		if port := int(anyToFloat(detail["port"])); port > 0 {
			access["port"] = port
		}
	}
	return &plugin.ProvisionResult{
		ExternalID: extID,
		AccessInfo: access,
		Status:     "provisioning",
	}, nil
}

// detail GET clouds/{id}，返回 data 对象（兼容外层再套一层 data）；失败返回 nil。
func (p *mofangPlugin) detail(ctx context.Context, extID string) map[string]any {
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/clouds/"+extID, nil)
	if err != nil || status < 200 || status >= 300 {
		hlog.CtxWarnf(ctx, "mofang detail %s: http %d err=%v", extID, status, err)
		return nil
	}
	var obj map[string]any
	if err := sonic.Unmarshal(data, &obj); err != nil {
		return nil
	}
	if d, ok := obj["data"].(map[string]any); ok {
		return d
	}
	return obj
}

func (p *mofangPlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	return p.simplePost(ctx, "v1/clouds/"+ref.ExternalID+"/suspend", map[string]any{"type": "due"})
}

func (p *mofangPlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	return p.simplePost(ctx, "v1/clouds/"+ref.ExternalID+"/unsuspend", nil)
}

func (p *mofangPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	data, status, err := p.httpDo(ctx, http.MethodDelete, "v1/clouds/"+ref.ExternalID, map[string]any{"force": 0})
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mofang terminate failed: http %d %s", status, truncate(data))
	}
	return nil
}

// ChangePlan PUT clouds/{id}，只改 CPU 和内存。
//
// 一个认得的键都没有时（比如流量超额限速发来的 net_rate_mbps）报「不支持」（包 ErrNeedsManual：不自动重试，
// 落任务的转待人工）。以前直接 return nil，上层当成功：客户收到「已限速」、本地记 limit，魔方云那边什么都没变。
func (p *mofangPlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	cfg := p.cfg()
	cpuKey, memKey := orDefault(cfg["spec_cpu_key"], "cpu"), orDefault(cfg["spec_mem_key"], "memory_gb")
	body := map[string]any{}
	if cpu := specInt(newSpecs, cpuKey); cpu > 0 {
		body["cpu"] = cpu
	}
	if memGB := specInt(newSpecs, memKey); memGB > 0 {
		body["memory"] = memGB * 1024
	}
	if len(body) == 0 {
		keys := make([]string, 0, len(newSpecs))
		for k := range newSpecs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return fmt.Errorf("%w：魔方云变配只支持 CPU（规格键 %s）和内存（规格键 %s），本次提交的 [%s] 都不支持，未发给魔方云",
			plugin.ErrNeedsManual, cpuKey, memKey, strings.Join(keys, ", "))
	}
	data, status, err := p.httpDo(ctx, http.MethodPut, "v1/clouds/"+ref.ExternalID, body)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mofang change plan failed: http %d %s", status, truncate(data))
	}
	return nil
}

func (p *mofangPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/clouds/"+ref.ExternalID+"/status", nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang status failed: http %d %s", status, truncate(data))
	}
	// 文档：/status 只回 {status, task, task_name}；实时 CPU/内存/带宽走 POST clouds/real_data {id:[...]}
	var sr struct {
		Status   string `json:"status"`
		Task     string `json:"task"`
		TaskName string `json:"task_name"`
	}
	_ = sonic.Unmarshal(data, &sr)
	metrics := map[string]any{}
	if sr.Task != "" {
		metrics["task"] = sr.Task
		metrics["task_name"] = sr.TaskName
	}
	if rd := p.realData(ctx, ref.ExternalID); rd != nil {
		for k, v := range rd {
			metrics[k] = v
		}
	}
	return &plugin.ResourceStatus{Status: mofangStatus(sr.Status), Metrics: metrics}, nil
}

// realData POST clouds/real_data {id:[id]} → 实时 cpu_usage / memory_usage / memory_total / current_in_bw...
// 拿不到返回 nil（状态查询不因指标失败而失败）。
func (p *mofangPlugin) realData(ctx context.Context, extID string) map[string]any {
	id, err := strconv.ParseInt(extID, 10, 64)
	if err != nil {
		return nil
	}
	data, status, err := p.httpDo(ctx, http.MethodPost, "v1/clouds/real_data", map[string]any{"id": []int64{id}})
	if err != nil || status < 200 || status >= 300 {
		return nil
	}
	for _, it := range extractList(data) {
		if int64(anyToFloat(it["id"])) == id {
			out := map[string]any{}
			for _, k := range []string{"cpu_usage", "memory_usage", "memory_total", "memory_usable", "current_in_bw", "current_out_bw", "current_read_byte", "current_write_byte"} {
				if v, ok := it[k]; ok {
					out[k] = v
				}
			}
			return out
		}
	}
	return nil
}

// Options 实现 plugin.OptionSource：为商品编辑页的动态下拉提供选项。
//   - region：GET v1/areas 全部区域
//   - node：  GET v1/nodes?area=<region> 该区域下节点
//   - os：    GET v1/images/available?area_id&node_id 选定区域+节点后的可用镜像
func (p *mofangPlugin) Options(ctx context.Context, field string, params map[string]string) ([]plugin.Option, error) {
	switch field {
	case "region":
		return p.listOptions(ctx, "v1/areas?per_page=500", "")
	case "node":
		q := url.Values{"per_page": {"500"}}
		if r := params["region"]; r != "" {
			q.Set("area", r)
		}
		return p.listOptions(ctx, "v1/nodes?"+q.Encode(), "")
	case "os":
		// 镜像按节点取：v1/node_images?node=<node>，返回按操作系统分组、
		// 每组内嵌 image[] 具体版本，image.id 即创建时的 os 参数。
		node := params["node"]
		if node == "" {
			return []plugin.Option{}, nil
		}
		return p.nodeImageOptions(ctx, node)
	}
	return nil, fmt.Errorf("mofang: 不支持的选项字段 %q", field)
}

// listOptions GET 一个列表接口并把每项抽成 {value:id, label:name[ extra]} 选项。
// labelExtra 为可选的附加展示字段名（如镜像的 version）。
func (p *mofangPlugin) listOptions(ctx context.Context, path, labelExtra string) ([]plugin.Option, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		// 这条错误会一路回到管理端的下拉框上。上游的响应体里可能带着账号信息、
		// 内部错误栈、甚至凭据回显——原样透出去等于把渠道的内部细节搬到浏览器里。
		// body 只进服务端日志，回给前端的只有"哪个接口、什么状态码"。
		hlog.CtxWarnf(ctx, "mofang %s: http %d %s", path, status, truncate(data))
		return nil, fmt.Errorf("mofang %s: 上游返回 http %d", path, status)
	}
	items := extractList(data)
	out := make([]plugin.Option, 0, len(items))
	for _, it := range items {
		id := anyToStr(it["id"])
		if id == "" {
			continue
		}
		name := anyToStr(firstNonEmpty(it, "name", "short_name", "hostname", "title"))
		if name == "" {
			name = id
		}
		if labelExtra != "" {
			if ex := anyToStr(it[labelExtra]); ex != "" {
				name += " " + ex
			}
		}
		out = append(out, plugin.Option{Value: id, Label: name})
	}
	return out, nil
}

// nodeImageOptions 拉取某节点的镜像列表并摊平为选项。
// 响应为镜像分组数组 [{id,name,image:[{id,name},...]},...]，
// 取内层 image 的 id 作为 os 值、name 作为标签（按「分组/镜像」展示）。
func (p *mofangPlugin) nodeImageOptions(ctx context.Context, node string) ([]plugin.Option, error) {
	// 文档：GET node_images?type=node&id=<节点>（老写法 ?node= 线上也认，按文档来）
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/node_images?type=node&id="+url.QueryEscape(node), nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang node_images: http %d %s", status, truncate(data))
	}
	groups := extractList(data)
	out := make([]plugin.Option, 0, 16)
	for _, g := range groups {
		gname := anyToStr(g["name"])
		for _, img := range toMapSlice(g["image"]) {
			id := anyToStr(img["id"])
			if id == "" {
				continue
			}
			label := anyToStr(img["name"])
			if label == "" {
				label = id
			}
			if gname != "" && !strings.HasPrefix(label, gname) {
				label = gname + " / " + label
			}
			out = append(out, plugin.Option{Value: id, Label: label})
		}
	}
	return out, nil
}

// 魔方云列表翻页（BatchMetrics）：每页要 500 台，最多翻这么多页（2 万台）。翻页参数 page（从 1 起）/ per_page、
// 响应 {data:[...], meta:{total}}，照官方 mf_cloud 模块（IdcsmartCloud.php 的列表调用、CloudLogic.php 读 meta.total）。
const mofangCloudsPerPage = 500

var mofangCloudsMaxPages = 40 // 变量只为测试能调小

// BatchMetrics 实现 plugin.MetricsSource：翻页拉取名下全部云主机的利用率。
//
// 魔方云 GET v1/clouds 列表已直接返回 cpu_usage / memory_usage / memory_total /
// current_in_bw / current_out_bw / traffic_used / traffic_percent 等字段，
// 因此用列表调用取代逐台 /status，请求量从 N 次降为 N/500 次。
//
// 以前只拉第一页 500 台：一台魔方云上超过 500 台机器（含不是本平台开的）时，后面的永远采不到。
// 什么时候停：拉够 meta.total 台；没有 total 时某页不满 per_page；某页一台新的都没有（上游不认 page，
// 每页都回第一页）；翻到 mofangCloudsMaxPages。上游把每页压得比 500 少时靠 total 接着翻。
// 第 2 页起出错：已拉到的连同错误一起返回（采集照用拉到的，这个接入点记成「没拉全」）。
func (p *mofangPlugin) BatchMetrics(ctx context.Context) ([]plugin.InstanceMetrics, error) {
	now := time.Now()
	seen := map[string]bool{}
	var out []plugin.InstanceMetrics
	for page := 1; ; page++ {
		path := fmt.Sprintf("v1/clouds?page=%d&per_page=%d", page, mofangCloudsPerPage)
		data, status, err := p.httpDo(ctx, http.MethodGet, path, nil)
		if err == nil && (status < 200 || status >= 300) {
			err = fmt.Errorf("mofang clouds list page %d: http %d %s", page, status, truncate(data))
		}
		if err != nil {
			return out, err
		}
		items := extractList(data)
		added := 0
		for _, it := range items {
			id := anyToStr(it["id"])
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			added++
			out = append(out, mofangMetricsOf(it, now))
		}
		total := mofangListTotal(data)
		totalText := "上游没给总数"
		if total >= 0 {
			totalText = fmt.Sprintf("上游说共 %d 台", total)
		}
		switch {
		case len(items) == 0, total >= 0 && len(seen) >= total:
			return out, nil
		case added == 0:
			hlog.CtxWarnf(ctx, "mofang clouds list: 第 %d 页没有新机器（上游可能不认 page 参数），停在 %d 台（%s）", page, len(out), totalText)
			return out, nil
		case total < 0 && len(items) < mofangCloudsPerPage:
			return out, nil
		case page >= mofangCloudsMaxPages:
			hlog.CtxWarnf(ctx, "mofang clouds list: 翻到安全上限 %d 页，停在 %d 台（%s）", page, len(out), totalText)
			return out, nil
		}
	}
}

// mofangListTotal 列表响应里的总条数（meta.total，兼容 total / data.total / data.meta.total）；没有返回 -1。
func mofangListTotal(raw []byte) int {
	var obj map[string]any
	if err := sonic.Unmarshal(raw, &obj); err != nil {
		return -1
	}
	pick := func(m map[string]any) (int, bool) {
		if meta, ok := m["meta"].(map[string]any); ok {
			if v, ok := meta["total"]; ok && anyToStr(v) != "" {
				return int(anyToFloat(v)), true
			}
		}
		if v, ok := m["total"]; ok && anyToStr(v) != "" {
			return int(anyToFloat(v)), true
		}
		return 0, false
	}
	if n, ok := pick(obj); ok {
		return n
	}
	if d, ok := obj["data"].(map[string]any); ok {
		if n, ok := pick(d); ok {
			return n
		}
	}
	return -1
}

// mofangMetricsOf 列表里的一台 → 采样。traffic_used 当 GB 用（单位核对见 #113 报告：没有接口文档能证明）。
func mofangMetricsOf(it map[string]any, now time.Time) plugin.InstanceMetrics {
	return plugin.InstanceMetrics{
		ExternalID:     anyToStr(it["id"]),
		CPUUsage:       anyToFloat(it["cpu_usage"]),
		MemUsage:       anyToFloat(it["memory_usage"]),
		MemTotalMB:     int64(anyToFloat(it["memory_total"])),
		MemUsedMB:      int64(anyToFloat(it["memory_total"]) - anyToFloat(it["memory_usable"])),
		BandwidthIn:    anyToFloat(it["current_in_bw"]),
		BandwidthOut:   anyToFloat(it["current_out_bw"]),
		TrafficUsedGB:  anyToFloat(it["traffic_used"]),
		TrafficPercent: anyToFloat(it["traffic_percent"]),
		DiskGB:         int64(anyToFloat(it["disk"])),
		Status:         anyToStr(it["status"]),
		CollectedAt:    now,
	}
}

func (p *mofangPlugin) simplePost(ctx context.Context, path string, body any) error {
	data, status, err := p.httpDo(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mofang %s failed: http %d %s", path, status, truncate(data))
	}
	return nil
}

// —— 小工具 ——

// mofangDiskPerfLevels 盘性能档位 → 限速（MB/s）与 IOPS；与前端预设「系统盘性能/数据盘性能」的档位编号对应。
var mofangDiskPerfLevels = map[int]struct{ mbps, iops int }{
	1: {0, 0},       // 普通硬盘：不限速
	2: {200, 3000},  // SSD
	3: {500, 10000}, // 高性能 NVMe
}

// mofangNetworkType 网络类型：既认魔方云原值（normal/vpc），也认向导档位编号（1 经典 / 2 VPC）。
func mofangNetworkType(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "vpc", "2":
		return "vpc"
	}
	return "normal"
}

// extractList 容忍魔方云不同版本的列表包裹结构，抽出对象数组：
// 直接数组 / {data:[...]} / {data:{list|rows|items|data:[...]}} / {list|rows|items:[...]}。
func extractList(raw []byte) []map[string]any {
	var arr []map[string]any
	if err := sonic.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return arr
	}
	var obj map[string]any
	if err := sonic.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	candidates := []any{obj["data"], obj["list"], obj["rows"], obj["items"]}
	if d, ok := obj["data"].(map[string]any); ok {
		candidates = append(candidates, d["list"], d["rows"], d["items"], d["data"])
	}
	for _, c := range candidates {
		if lst := toMapSlice(c); len(lst) > 0 {
			return lst
		}
	}
	return nil
}

func toMapSlice(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, e := range arr {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func firstNonEmpty(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && anyToStr(v) != "" {
			return v
		}
	}
	return nil
}

func init() { plugin.Register(&mofangPlugin{}) }

// ProvisionRetrySafe 实现 plugin.RetrySafety（2.6.3.1 R2h）：开通直接 POST 创建云主机，不按实例编号查重，
// 再做一遍会多建一台，不能。
func (*mofangPlugin) ProvisionRetrySafe() bool { return false }

// ChangePlanRetrySafe 实现 plugin.RetrySafety：变配 PUT clouds/{id}，CPU、内存是绝对值，再做一遍结果一样。
func (*mofangPlugin) ChangePlanRetrySafe() bool { return true }

func orDefaultInt(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}
