package provisioner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// 魔方云的可选能力：电源（含硬关机/硬重启）/ VNC / 快照 / 备份 / 重装 / IP 列表 /
// 流量曲线 / 安全组当防火墙 / 重置密码 / 救援系统。
//
// 接口路径、参数、响应字段以魔方云 APIDOC（/v1/doc，本次拿到的 v2.5.x 文档）为准，
// 调用方式对照智简魔方官方 mf_cloud PHP 模块（IdcsmartCloud.php v3.3.8）。
//
// 返回体约定：HTTP 2xx 即成功；列表类接口是 {data:[...], meta:{...}}，
// 用 extractList 兼容；失败时 body 里 error 字段是原因。
// 大部分写操作是**异步任务**（返回 taskid），HTTP 200 只代表任务已受理。

var _ plugin.PowerOperator = (*mofangPlugin)(nil)
var _ plugin.HardPowerOperator = (*mofangPlugin)(nil)
var _ plugin.WebConsoleProvider = (*mofangPlugin)(nil)
var _ plugin.SnapshotOperator = (*mofangPlugin)(nil)
var _ plugin.BackupOperator = (*mofangPlugin)(nil)
var _ plugin.OSReinstaller = (*mofangPlugin)(nil)
var _ plugin.IPOperator = (*mofangPlugin)(nil)
var _ plugin.MetricsHistorySource = (*mofangPlugin)(nil)
var _ plugin.FirewallOperator = (*mofangPlugin)(nil)
var _ plugin.PasswordSetter = (*mofangPlugin)(nil)
var _ plugin.RescueOperator = (*mofangPlugin)(nil)

// errMofangUnsupported 平台会把这类错误呈现为"该渠道不支持此功能"。
var errMofangUnsupported = errors.New("mofang: 该渠道暂不支持此操作")

// ---------- 电源 ----------

// Power 文档：POST clouds/{id}/on | off | reboot | hardoff | hard_reboot。
// start/stop/reboot 走 ACPI 软动作（与官方客户端按钮一致）；硬动作单独给出。
func (p *mofangPlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	var verb string
	switch action {
	case plugin.PowerStart:
		verb = "on"
	case plugin.PowerStop:
		verb = "off"
	case plugin.PowerReboot:
		verb = "reboot"
	case plugin.PowerHardStop:
		verb = "hardoff"
	case plugin.PowerHardReboot:
		verb = "hard_reboot"
	default:
		return fmt.Errorf("mofang: 不支持的电源动作 %q", action)
	}
	return p.simplePost(ctx, "v1/clouds/"+ref.ExternalID+"/"+verb, nil)
}

// SupportsHardPower 魔方云区分软硬动作。
func (p *mofangPlugin) SupportsHardPower() bool { return true }

// ---------- 控制台 ----------

// ConsoleTarget 实现 plugin.WebConsoleProvider：由平台代理的 noVNC 控制台。
//
// 文档：POST clouds/{id}/vnc → {token, vnc_pass, vnc_url(wss), vnc_url_http, vnc_url_https}。
//
// 早先实现的是 ConsoleProvider——把魔方云面板的 vnc_url_https（或自拼的 /v1/novnc 页面）
// 直接交给浏览器打开，等于把**上游管理面板的域名/入口**暴露给了终端客户。
// 现在改用 vnc_url（wss 裸流）：平台的控制台代理（/api/v1/console/ws/:token）在服务端
// 拨过去、把帧转给平台自带的 noVNC 页面，浏览器全程只看到平台自己的域名。
// 没回 wss 地址时**判失败而不是退回外链页面**——退回去就又把面板地址漏出去了。
func (p *mofangPlugin) ConsoleTarget(ctx context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	data, status, err := p.httpDo(ctx, http.MethodPost, "v1/clouds/"+ref.ExternalID+"/vnc", nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang vnc failed: http %d %s", status, truncate(data))
	}
	var vr struct {
		URL     string `json:"vnc_url"`
		Token   string `json:"token"`
		VNCPass string `json:"vnc_pass"`
	}
	_ = sonic.Unmarshal(data, &vr)
	if vr.URL == "" {
		return nil, errors.New("mofang vnc: 未返回 wss 控制台地址")
	}
	return &plugin.ConsoleTarget{
		URL: vr.URL,
		// 魔方云的 vnc 流是 websockify 系（面板自带 noVNC 直连它），按惯例声明 binary 子协议；
		// 上游不做子协议协商时忽略该头，无副作用
		Subprotocols: []string{"binary"},
		Password:     vr.VNCPass,
		Title:        "魔方云 #" + ref.ExternalID,
		TTLSeconds:   60,
	}, nil
}

// ---------- 快照 / 备份 ----------
//
// 快照与备份同一套接口，type=snap|backup 区分（文档「实例备份列表」）：
//   列表   GET  clouds/{id}/snapshots?type=snap|backup&per_page=999
//          → data[]{id, size(G), name, type, create_time, remarks, status(0 创建中 1 完成)}
//   创建   POST disks/{disk_id}/snapshots?hostid={id}  body {type, name}   ← 挂在系统盘上
//   还原   POST snapshots/{sid}/restore?hostid={id}
//   删除   DELETE snapshots/{sid}?hostid={id}
// hostid 是 **query 参数**（文档标注），用于校验快照归属，不能丢。
// 平台侧快照用 name 作标识、备份用 id：这里都用魔方云的数字 id，remarks 放到描述。

// 线上实测 size 是字符串（"20"），id/status 也可能是字符串：一律用 any 再转，
// 否则严格类型解析失败会把整条快照丢掉——第一次联调就是这样"看不到快照"的。
type mofangSnapItem struct {
	ID      int64
	Remarks string
	Name    string
	Status  int
	Created string
	SizeGB  int64
}

func mofangSnapFrom(it map[string]any) mofangSnapItem {
	return mofangSnapItem{
		ID:      int64(anyToFloat(it["id"])),
		Remarks: anyToStr(it["remarks"]),
		Name:    anyToStr(it["name"]),
		Status:  int(anyToFloat(it["status"])),
		Created: anyToStr(it["create_time"]),
		SizeGB:  int64(anyToFloat(it["size"])),
	}
}

func (p *mofangPlugin) listSnaps(ctx context.Context, ref plugin.ResourceRef, typ string) ([]mofangSnapItem, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet,
		"v1/clouds/"+ref.ExternalID+"/snapshots?per_page=999&type="+typ, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang %s list failed: http %d %s", typ, status, truncate(data))
	}
	var out []mofangSnapItem
	for _, it := range extractList(data) {
		if item := mofangSnapFrom(it); item.ID > 0 {
			out = append(out, item)
		}
	}
	return out, nil
}

// systemDiskID 取实例系统盘 id：GET clouds/{id} → disk[]{id, type(system|data), ...}。
func (p *mofangPlugin) systemDiskID(ctx context.Context, ref plugin.ResourceRef) (int64, error) {
	d := p.detail(ctx, ref.ExternalID)
	if d == nil {
		return 0, errors.New("mofang: 读取实例详情失败")
	}
	disks := toMapSlice(d["disk"])
	if len(disks) == 0 {
		return 0, errors.New("mofang: 实例详情里没有磁盘信息，无法定位系统盘")
	}
	for _, disk := range disks {
		if anyToStr(disk["type"]) == "system" {
			if id := int64(anyToFloat(disk["id"])); id > 0 {
				return id, nil
			}
		}
	}
	if id := int64(anyToFloat(disks[0]["id"])); id > 0 {
		return id, nil
	}
	return 0, errors.New("mofang: 磁盘记录缺少 id")
}

func (p *mofangPlugin) createSnap(ctx context.Context, ref plugin.ResourceRef, typ, name string) error {
	diskID, err := p.systemDiskID(ctx, ref)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" {
		name = typ + "-" + ref.InstanceNo + "-" + time.Now().Format("0102-1504")
	}
	return p.simplePost(ctx, "v1/disks/"+strconv.FormatInt(diskID, 10)+"/snapshots?hostid="+ref.ExternalID,
		map[string]any{"type": typ, "name": name})
}

func (p *mofangPlugin) restoreSnap(ctx context.Context, ref plugin.ResourceRef, id string) error {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return fmt.Errorf("mofang: 快照/备份标识必须是数字 id，收到 %q", id)
	}
	return p.simplePost(ctx, "v1/snapshots/"+id+"/restore?hostid="+ref.ExternalID, nil)
}

func (p *mofangPlugin) deleteSnap(ctx context.Context, ref plugin.ResourceRef, id string) error {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return fmt.Errorf("mofang: 快照/备份标识必须是数字 id，收到 %q", id)
	}
	data, status, err := p.httpDo(ctx, http.MethodDelete, "v1/snapshots/"+id+"?hostid="+ref.ExternalID, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mofang snapshot delete failed: http %d %s", status, truncate(data))
	}
	return nil
}

func (p *mofangPlugin) ListSnapshots(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Snapshot, error) {
	items, err := p.listSnaps(ctx, ref, "snap")
	if err != nil {
		return nil, err
	}
	out := make([]plugin.Snapshot, 0, len(items))
	for _, it := range items {
		desc := firstNonBlank(it.Remarks, it.Name)
		if it.Status == 0 {
			desc = strings.TrimSpace(desc + "（创建中）")
		}
		out = append(out, plugin.Snapshot{
			Name:        strconv.FormatInt(it.ID, 10),
			Description: desc,
			CreatedAt:   parseMofangTime(it.Created),
		})
	}
	return out, nil
}

func (p *mofangPlugin) CreateSnapshot(ctx context.Context, ref plugin.ResourceRef, name, description string) error {
	return p.createSnap(ctx, ref, "snap", firstNonBlank(name, description))
}

func (p *mofangPlugin) DeleteSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	return p.deleteSnap(ctx, ref, name)
}

func (p *mofangPlugin) RollbackSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	return p.restoreSnap(ctx, ref, name)
}

func (p *mofangPlugin) ListBackups(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Backup, error) {
	items, err := p.listSnaps(ctx, ref, "backup")
	if err != nil {
		return nil, err
	}
	out := make([]plugin.Backup, 0, len(items))
	for _, it := range items {
		note := firstNonBlank(it.Remarks, it.Name)
		if it.Status == 0 {
			note = strings.TrimSpace(note + "（创建中）")
		}
		out = append(out, plugin.Backup{
			ID:        strconv.FormatInt(it.ID, 10),
			SizeBytes: it.SizeGB << 30, // 文档：size 单位 G
			CreatedAt: parseMofangTime(it.Created),
			Note:      note,
		})
	}
	return out, nil
}

func (p *mofangPlugin) CreateBackup(ctx context.Context, ref plugin.ResourceRef) error {
	return p.createSnap(ctx, ref, "backup", "")
}

func (p *mofangPlugin) RestoreBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	return p.restoreSnap(ctx, ref, backupID)
}

func (p *mofangPlugin) DeleteBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	return p.deleteSnap(ctx, ref, backupID)
}

// ---------- 重装 ----------

// ListOSImages 文档：GET node_images?id=<节点>&type=node → [镜像组]{id, name, image[]{id, name, image_group_id, store_id}}。
// 返回的是**镜像组套镜像**，要展开取 image[]；组名当系统族。插件配置里没选节点时退回按区域。
func (p *mofangPlugin) ListOSImages(ctx context.Context) ([]plugin.OSImage, error) {
	cfg := p.cfg()
	switch {
	case strings.TrimSpace(cfg["node"]) != "":
		return p.listNodeImages(ctx, "v1/node_images?type=node&id="+strings.TrimSpace(cfg["node"]))
	case strings.TrimSpace(cfg["region"]) != "":
		return p.listNodeImages(ctx, "v1/node_images?type=area&id="+strings.TrimSpace(cfg["region"]))
	}
	return nil, errors.New("mofang: 插件未配置节点/区域，无法列出可用镜像")
}

var _ plugin.InstanceOSImageLister = (*mofangPlugin)(nil)

// ListOSImagesFor 实现 plugin.InstanceOSImageLister：按实例所在节点取镜像。
// 镜像按节点同步，重装白名单必须是这台机器所在节点的，而不是插件全局配置里的。
func (p *mofangPlugin) ListOSImagesFor(ctx context.Context, ref plugin.ResourceRef) ([]plugin.OSImage, error) {
	d := p.detail(ctx, ref.ExternalID)
	if d != nil {
		if node := anyToStr(firstNonEmpty(d, "node_id", "node")); node != "" && node != "0" {
			if _, err := strconv.Atoi(node); err == nil {
				return p.listNodeImages(ctx, "v1/node_images?type=node&id="+node)
			}
		}
		if area := anyToStr(firstNonEmpty(d, "area_id")); area != "" && area != "0" {
			return p.listNodeImages(ctx, "v1/node_images?type=area&id="+area)
		}
	}
	return p.ListOSImages(ctx)
}

// listNodeImages GET node_images 并展开为平台镜像列表。
func (p *mofangPlugin) listNodeImages(ctx context.Context, path string) ([]plugin.OSImage, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang images failed: http %d %s", status, truncate(data))
	}
	var out []plugin.OSImage
	for _, group := range extractList(data) {
		family := anyToStr(group["name"])
		images := toMapSlice(group["image"])
		if len(images) == 0 && anyToStr(group["filename"]) != "" {
			images = []map[string]any{group} // 个别版本直接返回平铺的镜像列表
		}
		for _, it := range images {
			id := anyToStr(it["id"])
			if id == "" || id == "0" {
				continue
			}
			out = append(out, plugin.OSImage{ID: id, Name: anyToStr(it["name"]), OS: family})
		}
	}
	return out, nil
}

// Reinstall 文档：PUT clouds/{id}/reinstall {os, password, password_type:0, port, format_data_disk:0}
// → {taskid, user, password, port(重装随机端口 v2.2.2+), system_disk_size}。
// 密码由平台生成；port 沿用创建时约定（Linux 22 / Windows 3389）；format_data_disk 固定 0。
func (p *mofangPlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	osID, err := strconv.ParseInt(strings.TrimSpace(imageID), 10, 64)
	if err != nil || osID <= 0 {
		return nil, fmt.Errorf("mofang reinstall: 镜像 id 必须是数字，收到 %q", imageID)
	}
	password := mofangPassword()
	body := map[string]any{
		"os":               osID,
		"password":         password,
		"password_type":    0,
		"port":             mofangPortFor(req.Extra),
		"format_data_disk": 0,
	}
	data, status, err := p.httpDo(ctx, http.MethodPut, "v1/clouds/"+ref.ExternalID+"/reinstall", body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang reinstall failed: http %d %s", status, truncate(data))
	}
	var rr struct {
		TaskID   int64  `json:"taskid"`
		User     string `json:"user"`
		Password string `json:"password"`
		Port     int    `json:"port"`
	}
	_ = sonic.Unmarshal(data, &rr)
	access := map[string]any{
		"password": firstNonBlank(rr.Password, password),
		"username": firstNonBlank(rr.User, "root"),
		"port":     body["port"],
		"os":       osID,
		"taskid":   rr.TaskID,
	}
	if rr.Port > 0 {
		access["port"] = rr.Port
	}
	return &plugin.ProvisionResult{ExternalID: ref.ExternalID, Status: "provisioning", AccessInfo: access}, nil
}

// ---------- 重置密码 / 救援 ----------

// ResetPassword 文档：PUT clouds/{id}/password {password, password_type:0} → {taskid}（v2.1.8 起异步）。
func (p *mofangPlugin) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	return p.SetPassword(ctx, ref, mofangPassword())
}

// SetPassword 实现 plugin.PasswordSetter：魔方云要求同时有大写、小写和数字，不合规的在本地就拒，不发过去。
func (p *mofangPlugin) SetPassword(ctx context.Context, ref plugin.ResourceRef, password string) (string, error) {
	if err := validateMofangPassword(password); err != nil {
		return "", fmt.Errorf("%w：%v", plugin.ErrPasswordPolicy, err)
	}
	data, status, err := p.httpDo(ctx, http.MethodPut, "v1/clouds/"+ref.ExternalID+"/password",
		map[string]any{"password": password, "password_type": 0})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("mofang reset password failed: http %d %s", status, truncate(data))
	}
	return password, nil
}

// EnterRescue 文档：POST clouds/{id}/rescue {type:0(跟随实例), temp_pass} → {taskid}。
// ExitRescue  文档：DELETE clouds/{id}/rescue。
func (p *mofangPlugin) EnterRescue(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	temp := mofangPassword()
	if err := p.simplePost(ctx, "v1/clouds/"+ref.ExternalID+"/rescue", map[string]any{"type": 0, "temp_pass": temp}); err != nil {
		return "", err
	}
	return temp, nil
}

func (p *mofangPlugin) ExitRescue(ctx context.Context, ref plugin.ResourceRef) error {
	data, status, err := p.httpDo(ctx, http.MethodDelete, "v1/clouds/"+ref.ExternalID+"/rescue", nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mofang exit rescue failed: http %d %s", status, truncate(data))
	}
	return nil
}

// ---------- IP ----------

// ListIPs 文档：GET clouds/{id}/ip → {network_type, public_ip[]{id, ip}, private_ip[], interface[]...}。
// 网关/掩码在详情的 network[].ipaddress[] 里，按 IP 对上。主 IP 是详情里的 mainip。
// 魔方云按**数量**加减 IP（PUT clouds/{id}/ip {ip_num}），与平台"绑定/解绑某个 IP"
// 的语义对不上，Attach/Detach 判不支持。
func (p *mofangPlugin) ListIPs(ctx context.Context, ref plugin.ResourceRef) ([]plugin.IPAddress, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/clouds/"+ref.ExternalID+"/ip", nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang ip list failed: http %d %s", status, truncate(data))
	}
	var obj map[string]any
	if err := sonic.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("mofang ip list: 响应不是 JSON: %s", truncate(data))
	}
	gateways := map[string]string{}
	mainIP := ""
	if d := p.detail(ctx, ref.ExternalID); d != nil {
		mainIP = anyToStr(d["mainip"])
		for _, nic := range toMapSlice(d["network"]) {
			for _, a := range toMapSlice(nic["ipaddress"]) {
				gateways[anyToStr(a["ipaddress"])] = anyToStr(a["gateway"])
			}
		}
	}
	var out []plugin.IPAddress
	for i, it := range toMapSlice(obj["public_ip"]) {
		ip := anyToStr(it["ip"])
		if ip == "" {
			continue
		}
		out = append(out, plugin.IPAddress{
			IP:      ip,
			Gateway: gateways[ip],
			Primary: (mainIP != "" && ip == mainIP) || (mainIP == "" && i == 0),
		})
	}
	return out, nil
}

func (p *mofangPlugin) AttachIP(ctx context.Context, ref plugin.ResourceRef, ip plugin.IPAddress) error {
	return errMofangUnsupported
}

func (p *mofangPlugin) DetachIP(ctx context.Context, ref plugin.ResourceRef, ip string) error {
	return errMofangUnsupported
}

// ---------- 流量曲线 ----------

// MetricsHistory 文档：GET clouds/{id}/flow_data?start_time=<ms>&end_time=<ms>
// → {data[]{time, in, out}, unit, type(1 小时 2 天 3 月)}。魔方云只给网络进出，
// CPU/内存没有历史序列（只有 real_data 实时值），这两项在曲线上留空。
func (p *mofangPlugin) MetricsHistory(ctx context.Context, ref plugin.ResourceRef, timeframe string) ([]plugin.MetricPoint, error) {
	now := time.Now()
	var span time.Duration
	switch timeframe {
	case plugin.TimeframeDay:
		span = 24 * time.Hour
	case plugin.TimeframeWeek:
		span = 7 * 24 * time.Hour
	case plugin.TimeframeMonth:
		span = 30 * 24 * time.Hour
	case plugin.TimeframeYear:
		span = 365 * 24 * time.Hour
	default:
		span = 6 * time.Hour // hour 档：魔方云最细是按小时聚合，取 6 个点才有曲线
	}
	path := fmt.Sprintf("v1/clouds/%s/flow_data?start_time=%d&end_time=%d&unit=KB",
		ref.ExternalID, now.Add(-span).UnixMilli(), now.UnixMilli())
	data, status, err := p.httpDo(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang flow_data failed: http %d %s", status, truncate(data))
	}
	// 单位以上游回的 data.unit 为准；没回就按请求的 KB
	factor := 1024.0
	var envelope struct {
		Data struct {
			Unit string `json:"unit"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &envelope) == nil && envelope.Data.Unit != "" {
		factor = flowUnitFactor(envelope.Data.Unit)
	}
	var out []plugin.MetricPoint
	for _, it := range extractList(data) {
		ts := parseMofangTime(anyToStr(it["time"]))
		if ts == 0 {
			continue
		}
		out = append(out, plugin.MetricPoint{
			Time:   ts,
			NetIn:  anyToFloat(it["in"]) * factor,
			NetOut: anyToFloat(it["out"]) * factor,
		})
	}
	return out, nil
}

// ---------- 防火墙（安全组） ----------
//
// 魔方云没有"实例级防火墙"，只有安全组：实例关联一个安全组（详情 security 字段，0=没有），
// 规则挂在安全组上。映射：
//   列表   GET  security_groups/{sg}/rules?list_type=all → data[]{id, direction(in|out), protocol, port, ip, description}
//   添加   POST security_groups/{sg}/rules {direction, protocol, port, ip, description}
//   删除   DELETE security_group_rules/{rule_id}
//   没有安全组时 POST security_groups {name, uid, hostid, type, create_default_rule:0} 建一个并关联
// 平台 FirewallRule 的 pos 用规则 id；加强版规则都是放行规则，action 固定 ACCEPT。

func (p *mofangPlugin) securityGroupID(ctx context.Context, ref plugin.ResourceRef, createIfMissing bool) (int64, error) {
	d := p.detail(ctx, ref.ExternalID)
	if d == nil {
		return 0, errors.New("mofang: 读取实例详情失败")
	}
	if sg := int64(anyToFloat(d["security"])); sg > 0 {
		return sg, nil
	}
	if !createIfMissing {
		return 0, nil
	}
	body := map[string]any{
		"name":                "sg-" + ref.InstanceNo,
		"description":         "由平台自动创建",
		"uid":                 int64(anyToFloat(d["user_id"])),
		"hostid":              ref.ExternalID,
		"type":                orDefault(anyToStr(d["type"]), "host"),
		"create_default_rule": 0,
	}
	data, status, err := p.httpDo(ctx, http.MethodPost, "v1/security_groups", body)
	if err != nil {
		return 0, err
	}
	if status < 200 || status >= 300 {
		return 0, fmt.Errorf("mofang create security group failed: http %d %s", status, truncate(data))
	}
	var obj map[string]any
	_ = sonic.Unmarshal(data, &obj)
	sg := int64(anyToFloat(obj["id"]))
	if sg == 0 {
		return 0, fmt.Errorf("mofang create security group: 响应无 id: %s", truncate(data))
	}
	return sg, nil
}

func (p *mofangPlugin) ListFirewallRules(ctx context.Context, ref plugin.ResourceRef) ([]plugin.FirewallRule, error) {
	sg, err := p.securityGroupID(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	if sg == 0 {
		return []plugin.FirewallRule{}, nil
	}
	data, status, err := p.httpDo(ctx, http.MethodGet, fmt.Sprintf("v1/security_groups/%d/rules?list_type=all&per_page=999", sg), nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang rules failed: http %d %s", status, truncate(data))
	}
	var out []plugin.FirewallRule
	for _, it := range extractList(data) {
		id := int(anyToFloat(it["id"]))
		if id <= 0 {
			continue
		}
		action := strings.ToUpper(orDefault(anyToStr(it["action"]), "accept"))
		out = append(out, plugin.FirewallRule{
			Pos:     id,
			Enable:  true,
			Type:    orDefault(anyToStr(it["direction"]), "in"),
			Action:  action,
			Proto:   mofangProtoToPlatform(anyToStr(it["protocol"])),
			Source:  anyToStr(it["ip"]),
			DPort:   anyToStr(it["port"]),
			Comment: anyToStr(it["description"]),
		})
	}
	return out, nil
}

func (p *mofangPlugin) AddFirewallRule(ctx context.Context, ref plugin.ResourceRef, rule plugin.FirewallRule) error {
	if strings.EqualFold(rule.Action, "DROP") || strings.EqualFold(rule.Action, "REJECT") {
		return errors.New("mofang: 安全组（加强版）只有放行规则，不支持拒绝规则")
	}
	sg, err := p.securityGroupID(ctx, ref, true)
	if err != nil {
		return err
	}
	direction := "in"
	if strings.EqualFold(rule.Type, "out") {
		direction = "out"
	}
	body := map[string]any{
		"direction":   direction,
		"protocol":    mofangProtoFromPlatform(rule.Proto, rule.DPort),
		"port":        orDefault(rule.DPort, "1-65535"),
		"ip":          orDefault(rule.Source, "0.0.0.0/0"),
		"description": rule.Comment,
	}
	if body["protocol"] == "icmp" || strings.HasPrefix(anyToStr(body["protocol"]), "all") {
		body["port"] = orDefault(rule.DPort, "1-65535")
	}
	return p.simplePost(ctx, fmt.Sprintf("v1/security_groups/%d/rules", sg), body)
}

func (p *mofangPlugin) DeleteFirewallRule(ctx context.Context, ref plugin.ResourceRef, pos int) error {
	if pos <= 0 {
		return errors.New("mofang: 规则 id 非法")
	}
	data, status, err := p.httpDo(ctx, http.MethodDelete, fmt.Sprintf("v1/security_group_rules/%d", pos), nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mofang delete rule failed: http %d %s", status, truncate(data))
	}
	return nil
}

// 协议映射：平台 tcp/udp/icmp/空(全部) ↔ 魔方云 all/all_tcp/all_udp/tcp/udp/icmp/…
func mofangProtoFromPlatform(proto, dport string) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "tcp":
		if dport == "" {
			return "all_tcp"
		}
		return "tcp"
	case "udp":
		if dport == "" {
			return "all_udp"
		}
		return "udp"
	case "icmp":
		return "icmp"
	case "", "all", "any":
		return "all"
	}
	return strings.ToLower(strings.TrimSpace(proto))
}

func mofangProtoToPlatform(proto string) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "all", "":
		return ""
	case "all_tcp", "tcp", "ssh", "telnet", "http", "https", "mssql", "oracle", "mysql", "rdp", "postgresql", "redis":
		return "tcp"
	case "all_udp", "udp":
		return "udp"
	case "icmp":
		return "icmp"
	}
	return strings.ToLower(strings.TrimSpace(proto))
}

// ---------- 小工具 ----------

// mofangStatus 把魔方云的实例状态映射到平台口径。文档 /status：
// unknown / wait_reboot / on / off / task / suspend / recycle / paused / cold_migrate / hot_migrate。
// 对照官方模块 CloudLogic::status()：on / wait_reboot / paused 算开机，off 关机，suspend 暂停；
// task 与迁移中归为 operating（有任务在跑，按钮应禁用），recycle（回收站）归为 terminated。
func mofangStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "wait_reboot", "paused", "running":
		return "running"
	case "off", "stopped":
		return "stopped"
	case "suspend", "suspended":
		return "suspended"
	case "task", "cold_migrate", "hot_migrate":
		return "operating"
	case "recycle":
		return "terminated"
	case "":
		return "unknown"
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// mofangPortFor 远程端口约定：Windows 镜像 3389，其余 22。商品开通参数里
// 显式给了 port 就用它。
func mofangPortFor(extra map[string]any) int {
	if extra != nil {
		if v := extraInt(extra, "port"); v > 0 {
			return v
		}
		if strings.Contains(strings.ToLower(anyToStr(extra["os_type"])), "win") {
			return 3389
		}
	}
	return 22
}

// parseMofangTime 兼容 "2006-01-02 15:04:05"（魔方云不带时区，按 Asia/Shanghai）与 Unix 秒/毫秒字符串。
func parseMofangTime(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n > 1e12 {
			n /= 1000
		}
		return n
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.Local
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "2006-01-02T15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// validateMofangPassword 魔方云密码规则（重装/重置接口原话）：6 位以上，不能以 "/" 开头，
// 只能是大小写字母、数字与 ~!@#$&*()_-+=|{}[];:<>?,./，且须同时含小写、大写、数字。
func validateMofangPassword(pw string) error {
	if len(pw) < 6 || len(pw) > 64 {
		return errors.New("长度须 6-64 位")
	}
	if strings.HasPrefix(pw, "/") {
		return errors.New("不能以 / 开头")
	}
	var up, lo, di bool
	for _, r := range pw {
		switch {
		case r >= 'A' && r <= 'Z':
			up = true
		case r >= 'a' && r <= 'z':
			lo = true
		case r >= '0' && r <= '9':
			di = true
		case strings.ContainsRune("~!@#$&*()_-+=|{}[];:<>?,./", r):
		default:
			return fmt.Errorf("含不允许的字符 %q", r)
		}
	}
	if !(up && lo && di) {
		return errors.New("须同时包含大写字母、小写字母和数字")
	}
	return nil
}
