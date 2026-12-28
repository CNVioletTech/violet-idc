package provisioner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// Proxmox 的第三批端用户能力：历史监控曲线、重装系统、ISO 挂载、附加 IP。
// rDNS 不实现——反解记录在 IP 提供方那侧，自建 PVE 没有权限改，
// 硬写一个空实现只会让能力探测失真（前端会以为能设，点了才报错）。

// ==================== 历史监控（plugin.MetricsHistorySource） ====================

var validTimeframes = map[string]bool{
	plugin.TimeframeHour: true, plugin.TimeframeDay: true, plugin.TimeframeWeek: true,
	plugin.TimeframeMonth: true, plugin.TimeframeYear: true,
}

// MetricsHistory 取 PVE 的 RRD 曲线。PVE 的 cpu 是 0-1 比例，这里统一换算成百分比；
// diskread/netin 等本来就是 B/s，原样透传。
func (p *proxmoxPlugin) MetricsHistory(ctx context.Context, ref plugin.ResourceRef, timeframe string) ([]plugin.MetricPoint, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	if !validTimeframes[timeframe] {
		timeframe = plugin.TimeframeHour
	}
	data, err := p.pveDo(ctx, http.MethodGet,
		"nodes/"+node+"/qemu/"+vmid+"/rrddata?timeframe="+timeframe+"&cf=AVERAGE", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.MetricPoint, 0, len(list))
	for _, it := range list {
		t := int64(anyToFloat(it["time"]))
		if t == 0 {
			continue
		}
		out = append(out, plugin.MetricPoint{
			Time:      t,
			CPU:       anyToFloat(it["cpu"]) * 100,
			MemUsed:   int64(anyToFloat(it["mem"])),
			MemTotal:  int64(anyToFloat(it["maxmem"])),
			DiskRead:  anyToFloat(it["diskread"]),
			DiskWrite: anyToFloat(it["diskwrite"]),
			NetIn:     anyToFloat(it["netin"]),
			NetOut:    anyToFloat(it["netout"]),
		})
	}
	return out, nil
}

// ==================== 重装系统（plugin.OSReinstaller） ====================

// pveVMIDRe PVE 的 vmid 一律是纯数字。凡是要被拼进 API **路径段**的 vmid
// 都先过这一关：重装时端用户选的模板 id、开通时运营填的 template、
// cluster/nextid 的返回值、external_id 里解出来的那个（见 splitRef）。
// 路径段一旦含 / 或 ..，请求就落到另一个资源上，而 PVE 是按路径授权的。
var pveVMIDRe = regexp.MustCompile(`^[0-9]+$`)

// ListOSImages 列全集群的模板 VM。用 cluster/resources 而不是逐节点查：
// 重装时用户只该看到"有哪些系统"，不必先知道自己的机器落在哪个节点。
func (p *proxmoxPlugin) ListOSImages(ctx context.Context) ([]plugin.OSImage, error) {
	data, err := p.pveDo(ctx, http.MethodGet, "cluster/resources?type=vm", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.OSImage, 0, 8)
	for _, it := range list {
		if anyToStr(it["template"]) != "1" {
			continue
		}
		vmid := anyToStr(it["vmid"])
		if vmid == "" {
			continue
		}
		name := anyToStr(it["name"])
		if name == "" {
			name = "vm-" + vmid
		}
		out = append(out, plugin.OSImage{ID: vmid, Name: name})
	}
	return out, nil
}

// Reinstall 重装：停机 → 销毁 → 用同一个 vmid 重新克隆模板 → 按规格配置 → 开机。
//
// PVE 没有"重装"这个动作，面板做的都是这套销毁重建。**系统盘连同数据一起没了**，
// 上层必须二次确认。vmid 与 VM 名保持不变，所以外部标识（node/vmid）不变，
// 快照/备份这些挂在 vmid 上的东西会随销毁一起消失，这也是重装应有的语义。
func (p *proxmoxPlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	template := imageID
	if template == "" {
		return nil, errors.New("proxmox reinstall: 未指定系统模板")
	}
	// 模板标识会被拼进 PVE API 路径，必须是纯数字 vmid，否则可以越权访问别的接口
	if !pveVMIDRe.MatchString(template) {
		return nil, errors.New("proxmox reinstall: 非法的系统模板标识")
	}
	if template == vmid {
		return nil, errors.New("proxmox reinstall: 目标模板就是该实例自身")
	}

	// 规格先算出来：缺 CPU / 内存的，克隆完才发现就晚了，那时原机器已经销毁。
	if _, err := p.specsOf(req); err != nil {
		return nil, fmt.Errorf("%w：%w", plugin.ErrReinstallNotStarted, err)
	}

	// 0. 先确认模板在这个节点上真的存在。
	//
	// 下面第 2 步是**不可逆销毁**：模板不存在时如果不先查，流程会走成
	// "机器已经删了 → 克隆报 500 → 用户的机器凭空消失"。上层的镜像白名单
	// 校验用的是 cluster/resources（全集群视角），模板落在别的节点、
	// 或者刚好在这两次调用之间被删掉，都会漏到这里来。
	// 查一次 config 便宜得多，也是唯一能在销毁前把这种情况挡住的地方。
	if _, err := p.pveDo(ctx, http.MethodGet,
		"nodes/"+node+"/qemu/"+url.PathEscape(template)+"/config", nil); err != nil {
		// 带上「没动过机器」的标记：平台据此把实例恢复成运行中，不然会一直卡在重装失败
		return nil, fmt.Errorf("%w：proxmox: 系统模板 %s 在节点 %s 上不可用：%w", plugin.ErrReinstallNotStarted, template, node, err)
	}

	// 0.5 确认这个 VMID 上的虚拟机还是这个实例的（与 Terminate 同一个理由：PVE 会复用删掉的 VMID，
	// 机器在 PVE 里被人手工删过之后，这个号可能已经是另一个客户的机器）。对不上就不动手。
	cur, found, err := p.locateVM(ctx, vmid)
	if err != nil {
		return nil, fmt.Errorf("proxmox reinstall: 核对虚拟机 %s 失败，已取消重装（原实例未做任何改动）: %w", vmid, err)
	}
	if !found {
		return nil, fmt.Errorf("proxmox reinstall: 集群里找不到虚拟机 %s，已取消重装；请到 PVE 核对", vmid)
	}
	if cur.template || ref.InstanceNo == "" || cur.name != ref.InstanceNo || (cur.node != "" && cur.node != node) {
		return nil, fmt.Errorf("proxmox reinstall: 虚拟机 %s 现在是节点 %s 上的「%s」，不是本实例（%s@%s），已取消重装（原实例未做任何改动）；请到 PVE 核对",
			vmid, cur.node, cur.name, ref.InstanceNo, node)
	}

	// 1. 停机（已经是关机状态时 PVE 也会返回任务，等它结束即可）
	if data, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/stop", url.Values{}); err == nil {
		_ = p.waitTaskFromData(ctx, node, data)
	}

	// 2. 销毁（purge=1 一并清掉备份任务/HA 等引用，否则重建会撞名）
	data, err := p.pveDo(ctx, http.MethodDelete, "nodes/"+node+"/qemu/"+vmid+"?purge=1", nil)
	if err != nil {
		return nil, fmt.Errorf("proxmox reinstall destroy: %w", err)
	}
	if err := p.waitTaskFromData(ctx, node, data); err != nil {
		return nil, fmt.Errorf("proxmox reinstall destroy: %w", err)
	}

	// 3. 用同一个 vmid 克隆目标模板
	form := url.Values{"newid": {vmid}, "name": {req.InstanceNo}, "full": {"1"}}
	if s := anyToStr(req.Extra["storage"]); s != "" {
		form.Set("storage", s)
	}
	//
	// 走到这里原 VM 已经被销毁了：克隆再失败，实例就处在"库里有、渠道没有"的
	// 悬空态，只能人工介入。错误信息必须把这件事说清楚（带上 node/vmid/模板），
	// 否则运维只能看到一句 "clone: http 500"，不知道机器已经没了。
	data, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+url.PathEscape(template)+"/clone", form)
	if err != nil {
		return nil, fmt.Errorf("proxmox reinstall: 原 VM %s/%s 已销毁，但从模板 %s 克隆失败，"+
			"实例当前无对应渠道资源，需人工在 PVE 上重建: %w", node, vmid, template, err)
	}
	if err := p.waitTaskFromData(ctx, node, data); err != nil {
		return nil, fmt.Errorf("proxmox reinstall: 原 VM %s/%s 已销毁，但从模板 %s 克隆未完成，"+
			"实例当前无对应渠道资源，需人工在 PVE 上确认: %w", node, vmid, template, err)
	}

	// 4. 恢复规格 + 新的初始密码，5. 扩盘，6. 开机
	cipass, err := p.applySpecs(ctx, node, vmid, req)
	if err != nil {
		return nil, err
	}
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/start", url.Values{}); err != nil {
		return nil, fmt.Errorf("proxmox reinstall start: %w", err)
	}
	return &plugin.ProvisionResult{
		ExternalID: node + "/" + vmid,
		AccessInfo: map[string]any{"node": node, "vmid": vmid, "ci_password": cipass, "reinstalled": true},
		Status:     "provisioning",
	}, nil
}

// pveSpecs 开通 / 重装要写到 VM 上的规格。
type pveSpecs struct {
	cpu, memGB, diskGB int
	bridge             string
}

// specsOf 规格优先取 req.Specs（规格模板），缺失时退回 req.Extra（商品开通参数）——
// 与 Provision 一致：把配置写死在商品开通参数、不建规格模板的商品，重装也要能取到。
func (p *proxmoxPlugin) specsOf(req plugin.ProvisionRequest) (pveSpecs, error) {
	cfg := p.cfg()
	s := pveSpecs{bridge: anyToStr(req.Extra["bridge"])}
	s.cpu = specInt(req.Specs, orDefault(cfg["spec_cpu_key"], "cpu"))
	if s.cpu <= 0 {
		s.cpu = extraInt(req.Extra, orDefault(cfg["spec_cpu_key"], "cpu"))
	}
	s.memGB = specInt(req.Specs, orDefault(cfg["spec_mem_key"], "memory_gb"))
	if s.memGB <= 0 {
		s.memGB = extraInt(req.Extra, orDefault(cfg["spec_mem_key"], "memory_gb"))
	}
	s.diskGB = specInt(req.Specs, orDefault(cfg["spec_disk_key"], "disk_gb"))
	if s.diskGB <= 0 {
		s.diskGB = extraInt(req.Extra, orDefault(cfg["spec_disk_key"], "disk_gb"))
	}
	if s.cpu <= 0 || s.memGB <= 0 {
		return s, fmt.Errorf("proxmox: 规格缺 CPU/内存 (cpu=%d mem=%d)", s.cpu, s.memGB)
	}
	return s, nil
}

// applySpecs 把规格写到 VM 上（CPU/内存/网桥/cloud-init 密码 + 扩盘），返回新的初始密码。
// Provision 与 Reinstall 共用，避免两边规格处理逐渐走偏。改配置、扩盘回的是异步任务（UPID）的，等任务做完再返回。
func (p *proxmoxPlugin) applySpecs(ctx context.Context, node, vmid string, req plugin.ProvisionRequest) (string, error) {
	s, err := p.specsOf(req)
	if err != nil {
		return "", err
	}
	cipass, err := randPassword()
	if err != nil {
		return "", err
	}
	conf := url.Values{
		"cores":      {strconv.Itoa(s.cpu)},
		"memory":     {strconv.Itoa(s.memGB * 1024)},
		"cipassword": {cipass},
	}
	if s.bridge != "" {
		conf.Set("net0", "virtio,bridge="+s.bridge)
	}
	data, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config", conf)
	if err != nil {
		return "", fmt.Errorf("proxmox set config: %w", err)
	}
	if err := p.waitTaskFromData(ctx, node, data); err != nil {
		return "", fmt.Errorf("proxmox set config: %w", err)
	}
	if s.diskGB > 0 {
		if err := p.resizeDiskIfLarger(ctx, node, vmid, s.diskGB); err != nil {
			return "", err
		}
	}
	return cipass, nil
}

// checkSpecs 改完配置以后读回来核对（2.6.3.1 R3-2）：没锁着、核数 / 内存是规格的值、系统盘不小于规格、网桥对、
// 设了 cloud-init 初始密码。对不上的返回错误，写明哪几项。
func (p *proxmoxPlugin) checkSpecs(ctx context.Context, node, vmid string, req plugin.ProvisionRequest) error {
	s, err := p.specsOf(req)
	if err != nil {
		return err
	}
	conf, err := p.vmConfig(ctx, node, vmid)
	if err != nil {
		return err
	}
	var bad []string
	if lock := anyToStr(conf["lock"]); lock != "" {
		bad = append(bad, "还锁着（"+lock+"）")
	}
	if got := anyToStr(conf["cores"]); got != strconv.Itoa(s.cpu) {
		bad = append(bad, fmt.Sprintf("核数是 %q，应为 %d", got, s.cpu))
	}
	// 新版 PVE 的内存可能写成 current=<MB>[,...]
	mem, _, _ := strings.Cut(strings.TrimPrefix(anyToStr(conf["memory"]), "current="), ",")
	if mem != strconv.Itoa(s.memGB*1024) {
		bad = append(bad, fmt.Sprintf("内存是 %q MB，应为 %d MB", mem, s.memGB*1024))
	}
	if s.diskGB > 0 {
		device := orDefault(p.cfg()["disk_device"], "scsi0")
		if got := diskGBOf(anyToStr(conf[device])); got < s.diskGB {
			bad = append(bad, fmt.Sprintf("系统盘 %d G，应不小于 %d G", got, s.diskGB))
		}
	}
	if s.bridge != "" && !strings.Contains(","+anyToStr(conf["net0"])+",", ",bridge="+s.bridge+",") {
		bad = append(bad, fmt.Sprintf("网卡 %q 不在网桥 %s 上", anyToStr(conf["net0"]), s.bridge))
	}
	if anyToStr(conf["cipassword"]) == "" {
		bad = append(bad, "没有 cloud-init 初始密码")
	}
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "；"))
	}
	return nil
}

// ==================== 光驱（plugin.ISOOperator） ====================

// isoStorage ISO 所在存储（渠道配置 iso_storage，默认 local）。
func (p *proxmoxPlugin) isoStorage() string {
	return orDefault(p.cfg()["iso_storage"], "local")
}

// anyNode 取集群里任意一个节点名。ISO 列表是存储维度的内容，
// 但 PVE 的内容接口挂在节点下，得先有个节点才能问。
func (p *proxmoxPlugin) anyNode(ctx context.Context) (string, error) {
	data, err := p.pveDo(ctx, http.MethodGet, "nodes", nil)
	if err != nil {
		return "", err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	for _, it := range list {
		if n := anyToStr(it["node"]); n != "" {
			return n, nil
		}
	}
	return "", errors.New("proxmox: 集群里没有可用节点")
}

func (p *proxmoxPlugin) ListISOs(ctx context.Context) ([]plugin.ISOImage, error) {
	node, err := p.anyNode(ctx)
	if err != nil {
		return nil, err
	}
	data, err := p.pveDo(ctx, http.MethodGet,
		"nodes/"+node+"/storage/"+p.isoStorage()+"/content?content=iso", nil)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	_ = sonic.Unmarshal(data, &list)
	out := make([]plugin.ISOImage, 0, len(list))
	for _, it := range list {
		volid := anyToStr(it["volid"])
		if volid == "" {
			continue
		}
		name := volid
		if i := strings.LastIndex(volid, "/"); i >= 0 {
			name = volid[i+1:]
		}
		out = append(out, plugin.ISOImage{
			ID: volid, Name: name, SizeBytes: int64(anyToFloat(it["size"])),
		})
	}
	return out, nil
}

// isoDrive 光驱设备名（渠道配置 iso_drive，默认 ide2 —— PVE 克隆模板的惯例位）。
func (p *proxmoxPlugin) isoDrive() string {
	return orDefault(p.cfg()["iso_drive"], "ide2")
}

func (p *proxmoxPlugin) CurrentISO(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return "", err
	}
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/config", nil)
	if err != nil {
		return "", err
	}
	var conf map[string]any
	_ = sonic.Unmarshal(data, &conf)
	v := anyToStr(conf[p.isoDrive()])
	if v == "" || strings.HasPrefix(v, "none") {
		return "", nil
	}
	// "local:iso/debian.iso,media=cdrom" → "local:iso/debian.iso"
	if i := strings.Index(v, ","); i > 0 {
		v = v[:i]
	}
	return v, nil
}

// AttachISO 只认 ISO 存储（iso_storage）里 iso 类型的卷：PVE 的光驱能挂任意卷，
// 不限制的话磁盘、备份也会被当成光驱挂上去。
func (p *proxmoxPlugin) AttachISO(ctx context.Context, ref plugin.ResourceRef, isoID string) error {
	file, ok := strings.CutPrefix(isoID, p.isoStorage()+":iso/")
	if !ok || file == "" || strings.ContainsAny(file, "/\\") {
		return errors.New("proxmox: 只能挂载 ISO 存储里的镜像")
	}
	return p.mountISO(ctx, ref, isoID)
}

// mountISO 把卷挂到光驱，不看是哪个存储：救援系统的 ISO 由站长在接入点里配置，可以放在别的存储。
func (p *proxmoxPlugin) mountISO(ctx context.Context, ref plugin.ResourceRef, isoID string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	if isoID == "" || strings.ContainsAny(isoID, " ,") {
		return errors.New("proxmox: 非法的 ISO 标识")
	}
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
		url.Values{p.isoDrive(): {isoID + ",media=cdrom"}})
	return err
}

// DetachISO 把光驱置空而不是删设备：删了下次挂载还得重新建，
// 而且带 cloud-init 的模板 ide2 常被占着，删设备容易误伤。
func (p *proxmoxPlugin) DetachISO(ctx context.Context, ref plugin.ResourceRef) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
		url.Values{p.isoDrive(): {"none,media=cdrom"}})
	return err
}

// ==================== 附加 IP（plugin.IPOperator） ====================

// ipconfig 形如 "ip=203.0.113.9/24,gw=203.0.113.1"
var (
	ipConfigIPRe = regexp.MustCompile(`ip=([0-9a-fA-F.:]+)(?:/(\d+))?`)
	ipConfigGWRe = regexp.MustCompile(`gw=([0-9a-fA-F.:]+)`)
	netMACRe     = regexp.MustCompile(`(?:virtio|e1000|rtl8139|vmxnet3)=([0-9A-Fa-f:]{17})`)
	netBridgeRe  = regexp.MustCompile(`bridge=([A-Za-z0-9_.-]+)`)
)

// vmConfig 拉一次 VM 配置（IP 相关操作都要先看现状）。
func (p *proxmoxPlugin) vmConfig(ctx context.Context, node, vmid string) (map[string]any, error) {
	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/config", nil)
	if err != nil {
		return nil, err
	}
	var conf map[string]any
	if err := sonic.Unmarshal(data, &conf); err != nil {
		return nil, err
	}
	return conf, nil
}

// ListIPs 读 cloud-init 的 ipconfig0..9。ipconfig0 视为主 IP（开通时分配的那个），
// 不允许解绑。rDNS 一律为空：PVE 侧没有这个概念。
func (p *proxmoxPlugin) ListIPs(ctx context.Context, ref plugin.ResourceRef) ([]plugin.IPAddress, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	conf, err := p.vmConfig(ctx, node, vmid)
	if err != nil {
		return nil, err
	}
	out := []plugin.IPAddress{}
	for i := 0; i < 10; i++ {
		raw := anyToStr(conf["ipconfig"+strconv.Itoa(i)])
		if raw == "" {
			continue
		}
		m := ipConfigIPRe.FindStringSubmatch(raw)
		if m == nil {
			continue // dhcp 之类，没有静态地址可展示
		}
		addr := plugin.IPAddress{IP: m[1], Primary: i == 0}
		if len(m) > 2 && m[2] != "" {
			addr.Prefix, _ = strconv.Atoi(m[2])
		}
		if g := ipConfigGWRe.FindStringSubmatch(raw); g != nil {
			addr.Gateway = g[1]
		}
		if mac := netMACRe.FindStringSubmatch(anyToStr(conf["net"+strconv.Itoa(i)])); mac != nil {
			addr.MAC = mac[1]
		}
		out = append(out, addr)
	}
	return out, nil
}

// AttachIP 找第一个空闲的 ipconfigN（N≥1）写入，并按需补一块同网桥的网卡。
//
// cloud-init 的网络配置在 VM 下次启动时才生效，调用方要提示用户重启——
// 这不是可以在 PVE 侧规避的，qm set 只改配置文件。
func (p *proxmoxPlugin) AttachIP(ctx context.Context, ref plugin.ResourceRef, ip plugin.IPAddress) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	// 地址会被拼进 ipconfigN 串，逗号/等号都是分隔符，必须是合法 IP
	if net.ParseIP(ip.IP) == nil {
		return errors.New("proxmox: 非法的附加 IP")
	}
	if ip.Gateway != "" && net.ParseIP(ip.Gateway) == nil {
		return errors.New("proxmox: 非法的网关地址")
	}
	if ip.Prefix != 0 {
		max := 128
		if net.ParseIP(ip.IP).To4() != nil {
			max = 32
		}
		if ip.Prefix < 1 || ip.Prefix > max {
			return errors.New("proxmox: 非法的掩码位数")
		}
	}
	conf, err := p.vmConfig(ctx, node, vmid)
	if err != nil {
		return err
	}
	slot := -1
	for i := 1; i < 10; i++ {
		if anyToStr(conf["ipconfig"+strconv.Itoa(i)]) == "" {
			slot = i
			break
		}
		if m := ipConfigIPRe.FindStringSubmatch(anyToStr(conf["ipconfig"+strconv.Itoa(i)])); m != nil && m[1] == ip.IP {
			return fmt.Errorf("proxmox: IP %s 已绑定在该实例上", ip.IP)
		}
	}
	if slot < 0 {
		return errors.New("proxmox: 网卡槽位已满（最多 9 个附加 IP）")
	}
	// 掩码位数缺省值必须分地址族取：IPv6 上 /24 是个荒唐的值
	//（它会把 2^104 个地址划进同一条子网），PVE 会照单全收写进 ipconfigN，
	// 结果是 VM 起来后路由表全错、这块附加网卡完全不通，
	// 而现象只在客户机里能看到——控制台这边一切"成功"。
	// IPv6 的单播接口前缀按 RFC 4291 就是 /64。
	prefix := ip.Prefix
	if prefix <= 0 {
		prefix = 64
		if net.ParseIP(ip.IP).To4() != nil {
			prefix = 24
		}
	}
	val := "ip=" + ip.IP + "/" + strconv.Itoa(prefix)
	if ip.Gateway != "" {
		val += ",gw=" + ip.Gateway
	}
	form := url.Values{"ipconfig" + strconv.Itoa(slot): {val}}
	// 没有对应网卡时补一块，桥接跟随 net0
	if anyToStr(conf["net"+strconv.Itoa(slot)]) == "" {
		bridge := "vmbr0"
		if b := netBridgeRe.FindStringSubmatch(anyToStr(conf["net0"])); b != nil {
			bridge = b[1]
		}
		form.Set("net"+strconv.Itoa(slot), "virtio,bridge="+bridge)
	}
	_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config", form)
	return err
}

// DetachIP 解绑附加 IP：连同当初一起加的那块网卡删掉。主 IP（ipconfig0）拒绝解绑。
func (p *proxmoxPlugin) DetachIP(ctx context.Context, ref plugin.ResourceRef, ip string) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	conf, err := p.vmConfig(ctx, node, vmid)
	if err != nil {
		return err
	}
	for i := 0; i < 10; i++ {
		key := "ipconfig" + strconv.Itoa(i)
		m := ipConfigIPRe.FindStringSubmatch(anyToStr(conf[key]))
		if m == nil || m[1] != ip {
			continue
		}
		if i == 0 {
			return errors.New("proxmox: 主 IP 不能解绑")
		}
		del := key
		if anyToStr(conf["net"+strconv.Itoa(i)]) != "" {
			del += ",net" + strconv.Itoa(i)
		}
		_, err = p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
			url.Values{"delete": {del}})
		return err
	}
	return fmt.Errorf("proxmox: 该实例上没有 IP %s", ip)
}
