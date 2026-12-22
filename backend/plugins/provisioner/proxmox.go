package provisioner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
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

// proxmoxPlugin Proxmox VE provisioner：直连 PVE API（8006），
// 开通 = 克隆模板 → 按规格设置 CPU/内存/磁盘 → 开机。
//
// 认证：API Token（Authorization: PVEAPIToken=<user@realm!tokenid>=<secret>），
// 无需登录换票、无过期刷新。请求体用 form 编码（全版本 PVE 兼容）。
//
// ExternalID 存 "node/vmid" 复合键（如 "pve1/105"）：PVE 的一切 VM 操作都要
// node 维度，只存 vmid 会在多节点集群里丢失定位信息。
//
// 幂等：Provision 先按实例名反查 /cluster/resources，命中即直接返回已有 VM，
// 支付重试/事件重放不会克隆出第二台。
type proxmoxPlugin struct {
	// cfgOverride 仅测试用：绕开 PluginManager 注入配置
	cfgOverride map[string]string
}

func (*proxmoxPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "proxmox",
		Type:        plugin.TypeProvisioner,
		Title:       "Proxmox VE",
		Version:     "1.0.0",
		Description: "直连 Proxmox VE：支付成功后克隆模板开通 KVM 虚拟机，支持停机/恢复/删除/变配/查状态/批量指标；端用户侧支持电源、快照、备份、防火墙、监控曲线、重装系统、ISO 挂载与附加 IP",
		ConfigSchema: []plugin.ConfigField{
			{Key: "api_url", Label: "API 地址", Type: plugin.FieldText, Required: true, Help: "如 https://pve.example.com:8006"},
			{Key: "token_id", Label: "API Token ID", Type: plugin.FieldText, Required: true, Help: "格式 user@realm!tokenid，如 root@pam!smart；需 VM.* 与 Datastore 权限"},
			{Key: "token_secret", Label: "API Token 密钥", Type: plugin.FieldPassword, Required: true, Secret: true},
			{Key: "insecure_tls", Label: "跳过证书校验", Type: plugin.FieldSelect, Default: "no",
				Options: []plugin.Option{{Value: "no", Label: "否（推荐）"}, {Value: "yes", Label: "是（自签证书环境）"}}},
			{Key: "disk_device", Label: "系统盘设备名", Type: plugin.FieldText, Default: "scsi0", Help: "模板系统盘的设备名，克隆后按规格扩容用"},
			{Key: "backup_storage", Label: "备份存储", Type: plugin.FieldText, Default: "local", Help: "客户自助备份写入的存储（需支持 backup 内容类型）"},
			{Key: "iso_storage", Label: "ISO 存储", Type: plugin.FieldText, Default: "local", Help: "客户可挂载的光盘镜像所在存储（需支持 iso 内容类型）"},
			{Key: "iso_drive", Label: "光驱设备名", Type: plugin.FieldText, Default: "ide2", Help: "挂载 ISO 用的设备位；PVE 克隆模板惯例是 ide2"},
			{Key: "rescue_iso", Label: "救援系统 ISO", Type: plugin.FieldText, Help: "如 local:iso/systemrescue.iso；填了才开放「救援系统」（挂载该 ISO 并从光驱引导）"},
			{Key: "ci_user", Label: "系统账号", Type: plugin.FieldText, Default: "root", Help: "模板 cloud-init 的用户名；重置密码通过 qemu-guest-agent 改这个账号，无 agent 时退回 cloud-init（重启生效）"},
			{Key: "spec_cpu_key", Label: "CPU 规格字段名", Type: plugin.FieldText, Default: "cpu"},
			{Key: "spec_mem_key", Label: "内存规格字段名", Type: plugin.FieldText, Default: "memory_gb", Help: "本地规格里表示内存(GB)的键，转 MB 传给 PVE"},
			{Key: "spec_disk_key", Label: "磁盘规格字段名", Type: plugin.FieldText, Default: "disk_gb", Help: "本地规格里表示系统盘(GB)的键；小于模板盘时不缩容"},
		},
		// 商品级参数全部动态下拉：节点 → 该节点上的模板/存储/网桥
		ProductParamSchema: []plugin.ConfigField{
			{Key: "node", Label: "节点", Type: plugin.FieldSelect, Remote: true, Placement: plugin.PlacementZone},
			{Key: "template", Label: "系统模板", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"node"}, Help: "该节点上 template=1 的 VM；克隆它开通"},
			{Key: "storage", Label: "目标存储", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"node"}, Placement: plugin.PlacementZone, Help: "留空则跟随模板所在存储"},
			{Key: "bridge", Label: "网桥", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"node"}, Placement: plugin.PlacementRoute, Help: "留空则跟随模板网卡配置"},
		},
	}
}

func (p *proxmoxPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("proxmox")
}

// PVE 客户端只有两种形态（校验证书 / 不校验），按 insecure_tls 各留一个单例。
//
// 原来每次调用都新建 http.Client + Transport：连接池跟着 Transport 走，
// 用完即弃等于每个请求都重新 TCP+TLS 握手，还把 keep-alive 连接堆在
// FIN_WAIT 里——开通一台机要打十几次 PVE API，代价是实打实的。
// Timeout 保持 30s 不变。
var (
	// 不跟随重定向：请求带着 PVEAPIToken，302 会把它送到重定向目标；
	// PVE 地址是后台可填的自由文本，跟随重定向等于把令牌交给填地址的人。
	// 传输层在拨号阶段拦内网地址（netguard.PluginTransport，自建内网 PVE 设 APP_PLUGIN_ALLOW_PRIVATE_URL=true）
	pveClientSecure = &http.Client{Timeout: 30 * time.Second, CheckRedirect: httpx.NoRedirect, Transport: netguard.PluginTransport()}
	pveClientOnce   sync.Once
	pveClientSkip   *http.Client
)

func (p *proxmoxPlugin) client() *http.Client {
	if !strings.EqualFold(p.cfg()["insecure_tls"], "yes") {
		return pveClientSecure
	}
	pveClientOnce.Do(func() {
		pveClientSkip = &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: httpx.NoRedirect,
			// 自签证书环境显式开启：跳过证书校验，拨号阶段照样拦内网地址
			Transport: netguard.PluginTransportInsecure(),
		}
	})
	return pveClientSkip
}

// pveDo 调 PVE API。path 相对 /api2/json；body 用 form 编码（兼容全部 PVE 版本）。
// 返回响应里 data 字段的原始 JSON。
func (p *proxmoxPlugin) pveDo(ctx context.Context, method, path string, form url.Values) ([]byte, error) {
	cfg := p.cfg()
	base := strings.TrimRight(cfg["api_url"], "/")
	if base == "" {
		return nil, errors.New("proxmox: api_url 未配置")
	}
	var rdr *strings.Reader
	if form != nil {
		rdr = strings.NewReader(form.Encode())
	} else {
		rdr = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/api2/json/"+strings.TrimLeft(path, "/"), rdr)
	if err != nil {
		return nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", "PVEAPIToken="+cfg["token_id"]+"="+cfg["token_secret"])
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var envelope struct {
		Data   sonicRaw `json:"data"`
		Errors any      `json:"errors"`
	}
	raw, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("proxmox %s %s: http %d %s", method, path, resp.StatusCode, truncate(raw))
	}
	if err := sonic.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("proxmox %s: 响应解析失败: %s", path, truncate(raw))
	}
	return envelope.Data, nil
}

// sonicRaw 延迟解析的原始 JSON（等价 json.RawMessage，配合 sonic 使用）。
type sonicRaw []byte

func (r *sonicRaw) UnmarshalJSON(b []byte) error {
	*r = append((*r)[:0], b...)
	return nil
}

// splitRef 解析 "node/vmid" 复合 ExternalID。
func splitRef(ref plugin.ResourceRef) (node, vmid string, err error) {
	parts := strings.SplitN(ref.ExternalID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("proxmox: 非法 external_id %q（应为 node/vmid）", ref.ExternalID)
	}
	// vmid 会被拼进十几处 API 路径，其中大多数没有再做转义。
	// external_id 是库里的值 —— 正常由本插件写入，但历史数据/人工改库都可能带脏，
	// 在唯一的解析入口挡一次比在每个调用点各补一次转义可靠。
	if !pveVMIDRe.MatchString(parts[1]) {
		return "", "", fmt.Errorf("proxmox: 非法 external_id %q（vmid 必须是数字）", ref.ExternalID)
	}
	return parts[0], parts[1], nil
}

// findByName 按 VM 名在集群资源里反查（幂等去重），连同运行状态（running / stopped，集群资源里没给是空串）。
// 读列表出错返回 err（2.6.3.1 R2h）：不能当成「没有」——上一次可能已经克隆出来了，调用方接着克隆就是第二台。
func (p *proxmoxPlugin) findByName(ctx context.Context, name string) (node, vmid, status string, found bool, err error) {
	data, err := p.pveDo(ctx, http.MethodGet, "cluster/resources?type=vm", nil)
	if err != nil {
		return "", "", "", false, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	for _, it := range list {
		if anyToStr(it["name"]) == name && anyToStr(it["template"]) != "1" {
			return anyToStr(it["node"]), anyToStr(it["vmid"]), anyToStr(it["status"]), true, nil
		}
	}
	return "", "", "", false, nil
}

// pveVM 集群资源里的一台虚拟机。
type pveVM struct {
	node, name string
	template   bool
}

// locateVM 在整个集群里按 VMID 找虚拟机（含迁移到别的节点的情况）。找不到返回 found=false。
func (p *proxmoxPlugin) locateVM(ctx context.Context, vmid string) (vm pveVM, found bool, err error) {
	data, err := p.pveDo(ctx, http.MethodGet, "cluster/resources?type=vm", nil)
	if err != nil {
		return pveVM{}, false, err
	}
	var list []map[string]any
	if err := sonic.Unmarshal(data, &list); err != nil {
		return pveVM{}, false, fmt.Errorf("proxmox: cluster/resources 解析失败: %w", err)
	}
	for _, it := range list {
		if anyToStr(it["vmid"]) != vmid {
			continue
		}
		return pveVM{node: anyToStr(it["node"]), name: anyToStr(it["name"]), template: anyToStr(it["template"]) == "1"}, true, nil
	}
	return pveVM{}, false, nil
}

// waitTask 轮询任务直到结束；克隆大模板可能较慢，上限 120s。
func (p *proxmoxPlugin) waitTask(ctx context.Context, node, upid string) error {
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/tasks/"+url.PathEscape(upid)+"/status", nil)
		if err != nil {
			return err
		}
		var st struct {
			Status     string `json:"status"`
			ExitStatus string `json:"exitstatus"`
		}
		_ = sonic.Unmarshal(data, &st)
		if st.Status == "stopped" {
			if st.ExitStatus != "OK" {
				return fmt.Errorf("proxmox task %s: %s", upid, st.ExitStatus)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return fmt.Errorf("proxmox task %s: 等待超时(120s)", upid)
}

func (p *proxmoxPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	cfg := p.cfg()
	pp := req.Extra
	node := anyToStr(pp["node"])
	template := anyToStr(pp["template"])
	if node == "" || template == "" {
		return nil, errors.New("proxmox provision: 商品未配置 节点(node)/系统模板(template)")
	}
	// template 是运营在商品开通参数里填的自由文本，会被直接拼进 PVE API 的
	// **路径段**（nodes/<node>/qemu/<template>/clone）。填成 "100/../../nodes/x/qemu/9"
	// 就能把这次请求打到另一台机器上；填带 ? 的还能追加 query 参数。
	// PVE 的 vmid 本来就只能是数字，先按这个事实挡住，再对 node 做路径转义。
	if !pveVMIDRe.MatchString(template) {
		return nil, fmt.Errorf("proxmox provision: 系统模板(template)必须是 PVE vmid 数字，当前为 %q", template)
	}
	// 规格缺失就别开始克隆了：先失败比克隆完再报错干净
	// 规格优先；商品把配置写死（不建规格）时从开通参数取
	cpu := specInt(req.Specs, orDefault(cfg["spec_cpu_key"], "cpu"))
	if cpu <= 0 {
		cpu = extraInt(pp, orDefault(cfg["spec_cpu_key"], "cpu"))
	}
	memGB := specInt(req.Specs, orDefault(cfg["spec_mem_key"], "memory_gb"))
	if memGB <= 0 {
		memGB = extraInt(pp, orDefault(cfg["spec_mem_key"], "memory_gb"))
	}
	if cpu <= 0 || memGB <= 0 {
		return nil, fmt.Errorf("proxmox provision: 规格缺 CPU/内存 (cpu=%d mem=%d)", cpu, memGB)
	}

	// 幂等：同名 VM 已存在（上一次克隆出来了、后面没做完或结果没写回）接着用，不再克隆一台，见 resumeProvision。
	// 查不了（列表读失败）就先报错，等下一次重试再查，不接着克隆（平台按「能安全重试」自动重试 PVE 的开通，R2h）。
	n, id, status, ok, err := p.findByName(ctx, req.InstanceNo)
	if err != nil {
		return nil, fmt.Errorf("proxmox provision: 按实例编号查重失败，暂不开通: %w", err)
	}
	if ok {
		return p.resumeProvision(ctx, n, id, status, req)
	}

	// 1. 取集群空闲 vmid
	data, err := p.pveDo(ctx, http.MethodGet, "cluster/nextid", nil)
	if err != nil {
		return nil, err
	}
	var vmid string
	_ = sonic.Unmarshal(data, &vmid)
	if vmid == "" {
		return nil, errors.New("proxmox provision: cluster/nextid 未返回可用 vmid")
	}
	// nextid 是对端返回的值，同样进路径。上游返回什么都当数字校验一遍，
	// 代价是一次正则、收益是这条链路上不存在"上游被顶替后就能拼路径"的假设。
	if !pveVMIDRe.MatchString(vmid) {
		return nil, fmt.Errorf("proxmox provision: cluster/nextid 返回了非法 vmid %q", vmid)
	}

	// 2. 克隆模板（full clone，独立磁盘）
	form := url.Values{
		"newid": {vmid},
		"name":  {req.InstanceNo},
		"full":  {"1"},
	}
	if s := anyToStr(pp["storage"]); s != "" {
		form.Set("storage", s)
	}
	data, err = p.pveDo(ctx, http.MethodPost,
		"nodes/"+url.PathEscape(node)+"/qemu/"+template+"/clone", form)
	if err != nil {
		return nil, fmt.Errorf("proxmox clone: %w", err)
	}
	var upid string
	_ = sonic.Unmarshal(data, &upid)
	if upid != "" {
		if err := p.waitTask(ctx, node, upid); err != nil {
			return nil, fmt.Errorf("proxmox clone: %w", err)
		}
	}

	// 3-4. 按规格改配置（CPU/内存/网桥/cloud-init 初始密码）并扩盘。
	// 与重装共用同一段逻辑，见 applySpecs。
	cipass, err := p.applySpecs(ctx, node, vmid, req)
	if err != nil {
		return nil, err
	}

	// 5. 开机
	if _, err := p.pveDo(ctx, http.MethodPost,
		"nodes/"+url.PathEscape(node)+"/qemu/"+vmid+"/status/start", url.Values{}); err != nil {
		return nil, fmt.Errorf("proxmox start: %w", err)
	}

	return &plugin.ProvisionResult{
		ExternalID: node + "/" + vmid,
		AccessInfo: map[string]any{"node": node, "vmid": vmid, "ci_password": cipass},
		Status:     "provisioning",
	}, nil
}

// resumeProvision 开通重试找到了上一次克隆出来的同名虚拟机（2.6.3.1 R3-2）：接着把开通做完，不再克隆一台。
//
// 上一次可能克隆成功、后面按规格改配置或扩盘失败（网络抖动、PVE 忙），也可能克隆超过 waitTask 的 120 秒报了超时
// （克隆还在 PVE 上跑，虚拟机锁着）。以前找到就只开机、返回成功：客户拿到模板规格、没有初始密码的机器；锁着的开机
// 失败也被忽略。现在：
//   - 还锁着（克隆、配置还没做完）：报错，不开机，等下次重试；
//   - 关着机：按订单规格改配置、扩盘、设 cloud-init 初始密码（同 applySpecs，核数内存是绝对值、磁盘只扩不缩，
//     重做一遍没有副作用），读回来核对对上了再开机，返回这次设的初始密码；改不成、核对不上都报错，不开机；
//   - 已经开机：上一次开通多半已经做完、只是结果没拿回来（开机在改配置之后），初始密码拿不回来。不自动关机重做
//     ——分不清它是不是已经交给客户在用了，转待人工。
func (p *proxmoxPlugin) resumeProvision(ctx context.Context, node, vmid, status string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	where := node + "/" + vmid
	if !pveVMIDRe.MatchString(vmid) {
		return nil, fmt.Errorf("proxmox provision: 集群资源里同名虚拟机的 vmid %q 不合法，暂不开通", vmid)
	}
	pn := url.PathEscape(node)
	if status == "" {
		// 集群资源里没给状态：单独查一次
		data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+pn+"/qemu/"+vmid+"/status/current", nil)
		if err != nil {
			return nil, fmt.Errorf("proxmox provision: 查上一次克隆的虚拟机 %s 的状态失败，暂不开机: %w", where, err)
		}
		var st struct {
			Status string `json:"status"`
		}
		_ = sonic.Unmarshal(data, &st)
		status = st.Status
	}
	if status != "stopped" {
		return nil, fmt.Errorf("%w：PVE 上同名虚拟机 %s 已经是「%s」状态，上一次开通可能已经做完、只是结果没拿回来，"+
			"平台拿不到它的初始密码，不自动重做。请到 PVE 核对规格，重置密码后在本地手动激活", plugin.ErrNeedsManual, where, status)
	}
	conf, err := p.vmConfig(ctx, pn, vmid)
	if err != nil {
		return nil, fmt.Errorf("proxmox provision: 读上一次克隆的虚拟机 %s 的配置失败，暂不开机: %w", where, err)
	}
	if lock := anyToStr(conf["lock"]); lock != "" {
		return nil, fmt.Errorf("proxmox provision: 上一次克隆的虚拟机 %s 还锁着（%s），克隆或配置还没做完，暂不开机，等下次重试", where, lock)
	}
	cipass, err := p.applySpecs(ctx, pn, vmid, req)
	if err != nil {
		return nil, fmt.Errorf("proxmox provision: 上一次克隆的虚拟机 %s 按规格改配置失败，暂不开机: %w", where, err)
	}
	if err := p.checkSpecs(ctx, pn, vmid, req); err != nil {
		return nil, fmt.Errorf("proxmox provision: 上一次克隆的虚拟机 %s 改完配置核对不上，暂不开机: %w", where, err)
	}
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+pn+"/qemu/"+vmid+"/status/start", url.Values{}); err != nil {
		return nil, fmt.Errorf("proxmox start: %w", err)
	}
	return &plugin.ProvisionResult{
		ExternalID: where,
		AccessInfo: map[string]any{"node": node, "vmid": vmid, "ci_password": cipass, "reused": true},
		Status:     "provisioning",
	}, nil
}

// diskSizeRe 从 PVE 磁盘配置串里抽 size（如 "local-lvm:vm-105-disk-0,size=40G"）
var diskSizeRe = regexp.MustCompile(`(?:^|,)size=(\d+)([MGT])`)

// diskGBOf 磁盘配置串里的大小（GB）；读不出来是 0。
func diskGBOf(conf string) int {
	m := diskSizeRe.FindStringSubmatch(conf)
	if len(m) != 3 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	switch m[2] {
	case "M":
		return n / 1024
	case "T":
		return n * 1024
	}
	return n
}

// resizeDiskIfLarger 查当前系统盘大小，目标更大才扩容（PVE 不支持缩盘）。
func (p *proxmoxPlugin) resizeDiskIfLarger(ctx context.Context, node, vmid string, targetGB int) error {
	device := orDefault(p.cfg()["disk_device"], "scsi0")
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/config", nil)
	if err != nil {
		return fmt.Errorf("proxmox read config: %w", err)
	}
	var confMap map[string]any
	_ = sonic.Unmarshal(data, &confMap)
	currentGB := diskGBOf(anyToStr(confMap[device]))
	if currentGB > 0 && targetGB <= currentGB {
		return nil // 不缩容
	}
	data, err = p.pveDo(ctx, http.MethodPut, "nodes/"+node+"/qemu/"+vmid+"/resize",
		url.Values{"disk": {device}, "size": {strconv.Itoa(targetGB) + "G"}})
	if err != nil {
		return fmt.Errorf("proxmox resize disk: %w", err)
	}
	// 新版 PVE 扩盘是异步任务（回 UPID）：等它做完，后面核对、开机才看得到新大小
	if err := p.waitTaskFromData(ctx, node, data); err != nil {
		return fmt.Errorf("proxmox resize disk: %w", err)
	}
	return nil
}

// setNetRate 设置/解除 net0 网卡限速。mbpsStr 为 Mbps 字符串，0=解除。
// PVE rate 单位是 MB/s：换算 rate = mbps / 8（保留两位）。
func (p *proxmoxPlugin) setNetRate(ctx context.Context, node, vmid, mbpsStr string) error {
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/config", nil)
	if err != nil {
		return fmt.Errorf("proxmox read config for rate: %w", err)
	}
	var confMap map[string]any
	_ = sonic.Unmarshal(data, &confMap)
	net0 := anyToStr(confMap["net0"])
	if net0 == "" {
		return errors.New("proxmox: 实例无 net0 网卡，无法限速")
	}
	// 去掉旧 rate 段
	parts := strings.Split(net0, ",")
	kept := parts[:0]
	for _, seg := range parts {
		if !strings.HasPrefix(strings.TrimSpace(seg), "rate=") {
			kept = append(kept, seg)
		}
	}
	newNet := strings.Join(kept, ",")
	mbps, _ := strconv.ParseFloat(mbpsStr, 64)
	if mbps > 0 {
		newNet += fmt.Sprintf(",rate=%.2f", mbps/8)
	}
	if _, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
		url.Values{"net0": {newNet}}); err != nil {
		return fmt.Errorf("proxmox set net rate: %w", err)
	}
	return nil
}

func (p *proxmoxPlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	// 欠费停机 = 强制 stop（不是暂停到内存），恢复时重新开机
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/stop", url.Values{})
	return err
}

func (p *proxmoxPlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/start", url.Values{})
	return err
}

func (p *proxmoxPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	// 删除前核对这台虚拟机确实是这个实例的：PVE 的 cluster/nextid 总是给最小的空闲号，
	// 删掉的 VMID 会被之后开通的新机器复用。管理员在 PVE 里手工删过机器之后，这条退订任务
	// 再按 node/vmid 直接删，删掉的就是另一个客户的机器（purge，盘一起删，不可恢复）。
	// 开通时按 InstanceNo 命名（Provision 的 clone name），名字对不上就报错不删、交给人核对；
	// 整个集群都找不到这个 VMID 视为已经删掉，按成功处理（删除幂等）。按集群查而不是按原节点查，
	// 是因为机器迁移到别的节点后原节点上会报「不存在」，那样会被误当成已删除。
	cur, found, err := p.locateVM(ctx, vmid)
	if err != nil {
		return fmt.Errorf("proxmox terminate: 删除前核对虚拟机 %s 失败: %w", vmid, err)
	}
	if !found {
		return nil
	}
	if cur.template || ref.InstanceNo == "" || cur.name != ref.InstanceNo {
		return fmt.Errorf("proxmox terminate: 虚拟机 %s 现在的名字是「%s」，不是本实例（%s），可能已被别的机器复用或被人改过名，拒绝删除；请到 PVE 核对后处理",
			vmid, cur.name, ref.InstanceNo)
	}
	if cur.node != "" {
		node = cur.node
	}
	// 先停机再删除。stop 是异步任务：不等它结束就 DELETE，PVE 会因
	// "VM is running - destroy failed" 拒绝（真机烟测踩到）。
	if data, e := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/stop", url.Values{}); e == nil {
		var upid string
		_ = sonic.Unmarshal(data, &upid)
		if upid != "" {
			_ = p.waitTask(ctx, node, upid)
		}
	}
	_, err = p.pveDo(ctx, http.MethodDelete,
		"nodes/"+node+"/qemu/"+vmid+"?purge=1&destroy-unreferenced-disks=1", nil)
	return err
}

func (p *proxmoxPlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	cfg := p.cfg()
	conf := url.Values{}
	if cpu := specInt(newSpecs, orDefault(cfg["spec_cpu_key"], "cpu")); cpu > 0 {
		conf.Set("cores", strconv.Itoa(cpu))
	}
	if memGB := specInt(newSpecs, orDefault(cfg["spec_mem_key"], "memory_gb")); memGB > 0 {
		conf.Set("memory", strconv.Itoa(memGB*1024))
	}
	// 网卡限速（流量配额管控下发）：rate 单位 MB/s，0=不限。
	// 需读当前 net0 配置保留 model/bridge，只改 rate 段。
	if rateStr := anyToStr(newSpecs["net_rate_mbps"]); rateStr != "" {
		if err := p.setNetRate(ctx, node, vmid, rateStr); err != nil {
			return err
		}
	}
	if len(conf) > 0 {
		if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config", conf); err != nil {
			return fmt.Errorf("proxmox change plan: %w", err)
		}
	}
	if diskGB := specInt(newSpecs, orDefault(cfg["spec_disk_key"], "disk_gb")); diskGB > 0 {
		return p.resizeDiskIfLarger(ctx, node, vmid, diskGB)
	}
	return nil
}

func (p *proxmoxPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/status/current", nil)
	if err != nil {
		return nil, err
	}
	var st map[string]any
	_ = sonic.Unmarshal(data, &st)
	maxmem := anyToFloat(st["maxmem"])
	memPct := 0.0
	if maxmem > 0 {
		memPct = anyToFloat(st["mem"]) / maxmem * 100
	}
	return &plugin.ResourceStatus{
		Status: anyToStr(st["status"]), // running / stopped
		Metrics: map[string]any{
			"cpu_usage":    anyToFloat(st["cpu"]) * 100, // PVE 给 0-1 比例
			"memory_usage": memPct,
			"memory_total": int64(maxmem / 1024 / 1024),
			"uptime":       anyToFloat(st["uptime"]),
		},
	}, nil
}

// BatchMetrics 实现 plugin.MetricsSource：一次 /cluster/resources 拉全集群 VM 利用率。
func (p *proxmoxPlugin) BatchMetrics(ctx context.Context) ([]plugin.InstanceMetrics, error) {
	data, err := p.pveDo(ctx, http.MethodGet, "cluster/resources?type=vm", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	now := time.Now()
	out := make([]plugin.InstanceMetrics, 0, len(list))
	for _, it := range list {
		if anyToStr(it["template"]) == "1" {
			continue
		}
		node, vmid := anyToStr(it["node"]), anyToStr(it["vmid"])
		if node == "" || vmid == "" {
			continue
		}
		maxmem := anyToFloat(it["maxmem"])
		memPct := 0.0
		if maxmem > 0 {
			memPct = anyToFloat(it["mem"]) / maxmem * 100
		}
		out = append(out, plugin.InstanceMetrics{
			ExternalID:  node + "/" + vmid,
			CPUUsage:    anyToFloat(it["cpu"]) * 100,
			MemUsage:    memPct,
			MemTotalMB:  int64(maxmem / 1024 / 1024),
			MemUsedMB:   int64(anyToFloat(it["mem"]) / 1024 / 1024),
			DiskGB:      int64(anyToFloat(it["maxdisk"]) / 1024 / 1024 / 1024),
			Status:      anyToStr(it["status"]),
			CollectedAt: now,
		})
	}
	return out, nil
}

// Options 实现 plugin.OptionSource：商品编辑页动态下拉。
func (p *proxmoxPlugin) Options(ctx context.Context, field string, params map[string]string) ([]plugin.Option, error) {
	switch field {
	case "node":
		data, err := p.pveDo(ctx, http.MethodGet, "nodes", nil)
		if err != nil {
			return nil, err
		}
		var list []map[string]any
		_ = sonic.Unmarshal(data, &list)
		out := make([]plugin.Option, 0, len(list))
		for _, it := range list {
			if n := anyToStr(it["node"]); n != "" {
				out = append(out, plugin.Option{Value: n, Label: n})
			}
		}
		return out, nil
	case "template":
		node := params["node"]
		if node == "" {
			return []plugin.Option{}, nil
		}
		// node 来自请求参数，拼进 PVE API 路径前必须转义
		data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+url.PathEscape(node)+"/qemu", nil)
		if err != nil {
			return nil, err
		}
		var list []map[string]any
		_ = sonic.Unmarshal(data, &list)
		out := make([]plugin.Option, 0, 8)
		for _, it := range list {
			if anyToStr(it["template"]) != "1" {
				continue
			}
			vmid := anyToStr(it["vmid"])
			label := anyToStr(it["name"])
			if label == "" {
				label = "vm-" + vmid
			}
			out = append(out, plugin.Option{Value: vmid, Label: label + " (" + vmid + ")"})
		}
		return out, nil
	case "storage":
		node := params["node"]
		if node == "" {
			return []plugin.Option{}, nil
		}
		data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+url.PathEscape(node)+"/storage", nil)
		if err != nil {
			return nil, err
		}
		var list []map[string]any
		_ = sonic.Unmarshal(data, &list)
		out := make([]plugin.Option, 0, 8)
		for _, it := range list {
			// 只列能放磁盘镜像且激活的存储
			if !strings.Contains(anyToStr(it["content"]), "images") || anyToStr(it["active"]) == "0" {
				continue
			}
			if s := anyToStr(it["storage"]); s != "" {
				out = append(out, plugin.Option{Value: s, Label: s})
			}
		}
		return out, nil
	case "bridge":
		node := params["node"]
		if node == "" {
			return []plugin.Option{}, nil
		}
		data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+url.PathEscape(node)+"/network?type=any_bridge", nil)
		if err != nil {
			return nil, err
		}
		var list []map[string]any
		_ = sonic.Unmarshal(data, &list)
		out := make([]plugin.Option, 0, 4)
		for _, it := range list {
			if b := anyToStr(it["iface"]); b != "" {
				out = append(out, plugin.Option{Value: b, Label: b})
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("proxmox: 不支持的选项字段 %q", field)
}

// randPassword 生成 16 位随机初始密码（cloud-init 用）。
//
// 熵源取不到时**返回错误**而不是回落到时间戳：时间戳派生的密码是可预测的
// （知道开通时刻就能把候选集缩到几千个），而这串密码就是这台机器的初始 root 口令。
// crypto/rand 在 Linux 上失败基本等于系统出了大问题，那种时候宁可开通失败。
func randPassword() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("proxmox: 生成初始密码失败(熵源不可用): %w", err)
	}
	return "Vm" + hex.EncodeToString(b) + "!", nil
}

// WithConfig 实现 plugin.Configurable：返回绑定接入点配置的独立副本。
func (*proxmoxPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &proxmoxPlugin{cfgOverride: cfg}
}

func init() { plugin.Register(&proxmoxPlugin{}) }

// ProvisionRetrySafe 实现 plugin.RetrySafety（2.6.3.1 R2h）：开通先按实例编号找同名虚拟机，找不到才取新 vmid 克隆；
// 找的那一步出错直接报错（不当成「没有」接着克隆）。上一次克隆到一半、结果没写回的，重试认得出来，接着按规格改配置、
// 核对、开机（R3-2，见 resumeProvision），不会多建一台，也不会把模板规格、没有初始密码的机器当成开通成功。
func (*proxmoxPlugin) ProvisionRetrySafe() bool { return true }

// ChangePlanRetrySafe 实现 plugin.RetrySafety：变配把核数、内存、网卡限速设成绝对值，磁盘只在比现在大时才扩，再做一遍结果一样。
func (*proxmoxPlugin) ChangePlanRetrySafe() bool { return true }

// Power 实现 plugin.PowerOperator：终端用户电源自助操作。
// stop 用 shutdown（ACPI 软关机，给系统落盘机会）；欠费停机走 Suspend（强制 stop）。
func (p *proxmoxPlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	// 软动作 shutdown/reboot 走 ACPI；硬动作 stop/reset 直接断电（见 proxmox_console.go pvePowerVerb）
	verb, err := pvePowerVerb(action)
	if err != nil {
		return err
	}
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/"+verb, url.Values{})
	return err
}

// ==================== 快照（plugin.SnapshotOperator） ====================

func (p *proxmoxPlugin) ListSnapshots(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Snapshot, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/snapshot", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.Snapshot, 0, len(list))
	for _, it := range list {
		name := anyToStr(it["name"])
		if name == "current" {
			// PVE 的 "current" 是"你在这里"伪节点，不是真快照
			continue
		}
		out = append(out, plugin.Snapshot{
			Name:        name,
			Description: anyToStr(it["description"]),
			CreatedAt:   int64(anyToFloat(it["snaptime"])),
		})
	}
	return out, nil
}

func (p *proxmoxPlugin) CreateSnapshot(ctx context.Context, ref plugin.ResourceRef, name, description string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	form := url.Values{"snapname": {name}}
	if description != "" {
		form.Set("description", description)
	}
	data, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/snapshot", form)
	if err != nil {
		return err
	}
	return p.waitTaskFromData(ctx, node, data)
}

func (p *proxmoxPlugin) DeleteSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	data, err := p.pveDo(ctx, http.MethodDelete,
		"nodes/"+node+"/qemu/"+vmid+"/snapshot/"+url.PathEscape(name), nil)
	if err != nil {
		return err
	}
	return p.waitTaskFromData(ctx, node, data)
}

func (p *proxmoxPlugin) RollbackSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	data, err := p.pveDo(ctx, http.MethodPost,
		"nodes/"+node+"/qemu/"+vmid+"/snapshot/"+url.PathEscape(name)+"/rollback", url.Values{})
	if err != nil {
		return err
	}
	return p.waitTaskFromData(ctx, node, data)
}

// waitTaskFromData data 若是 UPID 字符串则等任务结束；空则视为同步完成。
func (p *proxmoxPlugin) waitTaskFromData(ctx context.Context, node string, data []byte) error {
	var upid string
	_ = sonic.Unmarshal(data, &upid)
	if upid == "" {
		return nil
	}
	return p.waitTask(ctx, node, upid)
}

// ==================== 备份（plugin.BackupOperator） ====================

// backupStorage 备份目标存储（渠道配置 backup_storage，默认 local）。
func (p *proxmoxPlugin) backupStorage() string {
	return orDefault(p.cfg()["backup_storage"], "local")
}

func (p *proxmoxPlugin) ListBackups(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Backup, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	data, err := p.pveDo(ctx, http.MethodGet,
		"nodes/"+node+"/storage/"+p.backupStorage()+"/content?content=backup&vmid="+vmid, nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.Backup, 0, len(list))
	for _, it := range list {
		out = append(out, plugin.Backup{
			ID:        anyToStr(it["volid"]),
			SizeBytes: int64(anyToFloat(it["size"])),
			CreatedAt: int64(anyToFloat(it["ctime"])),
			Note:      anyToStr(it["notes"]),
		})
	}
	return out, nil
}

func (p *proxmoxPlugin) CreateBackup(ctx context.Context, ref plugin.ResourceRef) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	// mode=snapshot：不停机备份；zstd 压缩
	data, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/vzdump", url.Values{
		"vmid":     {vmid},
		"storage":  {p.backupStorage()},
		"mode":     {"snapshot"},
		"compress": {"zstd"},
	})
	if err != nil {
		return err
	}
	return p.waitTaskFromData(ctx, node, data)
}

func (p *proxmoxPlugin) RestoreBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	// qmrestore 语义：同 vmid + force=1 覆盖恢复
	data, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu", url.Values{
		"vmid":    {vmid},
		"archive": {backupID},
		"force":   {"1"},
	})
	if err != nil {
		return err
	}
	return p.waitTaskFromData(ctx, node, data)
}

func (p *proxmoxPlugin) DeleteBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	node, _, err := splitRef(ref)
	if err != nil {
		return err
	}
	_, err = p.pveDo(ctx, http.MethodDelete,
		"nodes/"+node+"/storage/"+p.backupStorage()+"/content/"+url.PathEscape(backupID), nil)
	return err
}

// ==================== 防火墙（plugin.FirewallOperator） ====================

func (p *proxmoxPlugin) ListFirewallRules(ctx context.Context, ref plugin.ResourceRef) ([]plugin.FirewallRule, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/firewall/rules", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.FirewallRule, 0, len(list))
	for _, it := range list {
		out = append(out, plugin.FirewallRule{
			Pos:     int(anyToFloat(it["pos"])),
			Enable:  anyToStr(it["enable"]) == "1",
			Type:    anyToStr(it["type"]),
			Action:  anyToStr(it["action"]),
			Proto:   anyToStr(it["proto"]),
			Source:  anyToStr(it["source"]),
			Dest:    anyToStr(it["dest"]),
			DPort:   anyToStr(it["dport"]),
			Comment: anyToStr(it["comment"]),
		})
	}
	return out, nil
}

func (p *proxmoxPlugin) AddFirewallRule(ctx context.Context, ref plugin.ResourceRef, rule plugin.FirewallRule) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	form := url.Values{
		"type":   {orDefault(rule.Type, "in")},
		"action": {orDefault(rule.Action, "ACCEPT")},
		"enable": {"1"},
	}
	if !rule.Enable {
		form.Set("enable", "0")
	}
	for k, v := range map[string]string{
		"proto": rule.Proto, "source": rule.Source, "dest": rule.Dest,
		"dport": rule.DPort, "comment": rule.Comment,
	} {
		if v != "" {
			form.Set(k, v)
		}
	}
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/firewall/rules", form)
	return err
}

func (p *proxmoxPlugin) DeleteFirewallRule(ctx context.Context, ref plugin.ResourceRef, pos int) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	_, err = p.pveDo(ctx, http.MethodDelete,
		"nodes/"+node+"/qemu/"+vmid+"/firewall/rules/"+strconv.Itoa(pos), nil)
	return err
}
