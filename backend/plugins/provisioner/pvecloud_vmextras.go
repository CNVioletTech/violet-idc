package provisioner

// PVE Cloud 的可选能力：电源（含硬关机/硬重启）/ 重置密码 / 救援 / 重装 / 快照 / 备份 /
// 防火墙（安全策略）/ 历史曲线 / 平台代理的 noVNC 控制台。
//
// 路径与字段以 pve-cloud master 的 handler/dto 为准：
//
//	电源     POST /instances/{id}/start|stop|restart|hard-stop|hard-restart            → {taskId}
//	改密     POST /instances/{id}/reset-password {password}                             → {taskId}（密码由本插件生成）
//	救援     POST /instances/{id}/rescue {imageId, password} / POST .../rescue-exit     → {taskId}（imageId 取接入点 rescue_image_id）
//	重装     POST /instances/{id}/reinstall {osTemplate, password}                     → {taskId}
//	镜像     GET  /images?type=template|lxc                                             → [{id,name,type,osType,osFamily}]
//	快照     GET/POST /instances/{id}/snapshots · POST .../snapshots/{sid}/restore · DELETE .../snapshots/{sid}
//	备份     GET /backups?instanceId= · POST /backups {instanceId,name} · POST /backups/{id}/restore · DELETE /backups/{id}
//	防火墙   /security-policies（策略挂在实例所在 VPC 上：本插件为每台实例维护一条 sg-<InstanceNo> 策略，
//	         规则整体 PUT 回写；pos = 规则在列表里的序号）
//	曲线     GET /instances/{id}/rrddata?timeframe=hour|day|week|month|year → [{time,cpu,mem,maxmem,netin,netout,diskread,diskwrite}]
//	控制台   GET /instances/{id}/vnc-ws?token=<JWT>（子协议 binary）；JWT 由 SSO 票据换得（见 pvecloud_customer.go）
//
// 写操作大多是异步任务（HTTP 200 只代表任务已受理）。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.PowerOperator = (*pvecloudPlugin)(nil)
var _ plugin.HardPowerOperator = (*pvecloudPlugin)(nil)
var _ plugin.PasswordSetter = (*pvecloudPlugin)(nil)
var _ plugin.RescueOperator = (*pvecloudPlugin)(nil)
var _ plugin.OSReinstaller = (*pvecloudPlugin)(nil)
var _ plugin.InstanceOSImageLister = (*pvecloudPlugin)(nil)
var _ plugin.SnapshotOperator = (*pvecloudPlugin)(nil)
var _ plugin.BackupOperator = (*pvecloudPlugin)(nil)
var _ plugin.FirewallOperator = (*pvecloudPlugin)(nil)
var _ plugin.MetricsHistorySource = (*pvecloudPlugin)(nil)
var _ plugin.MetricsSource = (*pvecloudPlugin)(nil)
var _ plugin.OptionSource = (*pvecloudPlugin)(nil)
var _ plugin.WebConsoleProvider = (*pvecloudPlugin)(nil)

// ---------- 电源 ----------

func (p *pvecloudPlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	var verb string
	switch action {
	case plugin.PowerStart:
		verb = "start"
	case plugin.PowerStop:
		verb = "stop"
	case plugin.PowerReboot:
		verb = "restart"
	case plugin.PowerHardStop:
		verb = "hard-stop"
	case plugin.PowerHardReboot:
		verb = "hard-restart"
	default:
		return fmt.Errorf("pvecloud: 不支持的电源动作 %q", action)
	}
	return p.post(ctx, "/api/v1/instances/"+ref.ExternalID+"/"+verb, nil)
}

func (p *pvecloudPlugin) SupportsHardPower() bool { return true }

// ---------- 重置密码 / 救援 ----------

// ResetPassword 上游要求调用方传密码：本插件生成后下发并返回。
func (p *pvecloudPlugin) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	return p.SetPassword(ctx, ref, pvecloudPassword())
}

// SetPassword 实现 plugin.PasswordSetter。
func (p *pvecloudPlugin) SetPassword(ctx context.Context, ref plugin.ResourceRef, password string) (string, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return "", err
	}
	if err := p.post(ctx, "/api/v1/instances/"+ref.ExternalID+"/reset-password", map[string]any{"password": password}); err != nil {
		return "", err
	}
	return password, nil
}

func (p *pvecloudPlugin) EnterRescue(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return "", err
	}
	img := strings.TrimSpace(p.cfg()["rescue_image_id"])
	if img == "" {
		return "", errors.New("pvecloud: 接入点未配置 rescue_image_id，无法进入救援系统")
	}
	if err := pvecloudCheckID(img); err != nil {
		return "", err
	}
	temp := pvecloudPassword()
	if err := p.post(ctx, "/api/v1/instances/"+ref.ExternalID+"/rescue", map[string]any{"imageId": img, "password": temp}); err != nil {
		return "", err
	}
	return temp, nil
}

func (p *pvecloudPlugin) ExitRescue(ctx context.Context, ref plugin.ResourceRef) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	return p.post(ctx, "/api/v1/instances/"+ref.ExternalID+"/rescue-exit", nil)
}

// ---------- 重装 / 镜像 ----------

// ListOSImages 全部 KVM 模板（GET /images?type=template）；平台「同步镜像」用它入库。
func (p *pvecloudPlugin) ListOSImages(ctx context.Context) ([]plugin.OSImage, error) {
	return p.osImages(ctx, "template")
}

// ListOSImagesFor 按实例类型取：LXC 实例只能装 lxc 模板，KVM 只能装 template。
func (p *pvecloudPlugin) ListOSImagesFor(ctx context.Context, ref plugin.ResourceRef) ([]plugin.OSImage, error) {
	typ := "template"
	if inst, err := p.instance(ctx, ref.ExternalID); err == nil && strings.EqualFold(inst.Type, "lxc") {
		typ = "lxc"
	}
	return p.osImages(ctx, typ)
}

func (p *pvecloudPlugin) osImages(ctx context.Context, typ string) ([]plugin.OSImage, error) {
	imgs, err := p.listImages(ctx, typ)
	if err != nil {
		return nil, err
	}
	out := make([]plugin.OSImage, 0, len(imgs))
	for _, it := range imgs {
		if it.ID == "" {
			continue
		}
		name := it.Name
		if it.Version != "" && !strings.Contains(name, it.Version) {
			name += " " + it.Version
		}
		out = append(out, plugin.OSImage{ID: it.ID, Name: name, OS: firstNonBlank(it.OSFamily, it.OSType)})
	}
	return out, nil
}

// Reinstall POST /instances/{id}/reinstall {osTemplate, password}（异步）。
func (p *pvecloudPlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return nil, err
	}
	imageID = strings.TrimSpace(imageID)
	if err := pvecloudCheckID(imageID); err != nil {
		return nil, fmt.Errorf("pvecloud reinstall: 镜像 id 非法 %q", imageID)
	}
	password := pvecloudPassword()
	var rr struct {
		TaskID string `json:"taskId"`
	}
	if err := p.postInto(ctx, http.MethodPost, "/api/v1/instances/"+ref.ExternalID+"/reinstall",
		map[string]any{"osTemplate": imageID, "password": password}, "", &rr); err != nil {
		return nil, err
	}
	user, port := "root", 22
	access := map[string]any{"os": imageID, "taskid": rr.TaskID}
	if img := p.imageByID(ctx, imageID); img != nil {
		access[plugin.AccessOSName] = img.Name
		if img.isWindows() {
			user, port = "Administrator", 3389
		}
	}
	access[plugin.AccessUsername] = user
	access[plugin.AccessPassword] = password
	access[plugin.AccessPort] = port
	return &plugin.ProvisionResult{ExternalID: ref.ExternalID, Status: "provisioning", AccessInfo: access}, nil
}

// ---------- 快照 ----------

type pvSnapshot struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	CreatedAt   string `json:"createdAt"`
}

// ListSnapshots 平台侧用上游快照 id 作 Name（回滚/删除按 id），展示名放 Description。
func (p *pvecloudPlugin) ListSnapshots(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Snapshot, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return nil, err
	}
	var items []pvSnapshot
	if err := p.get(ctx, "/api/v1/instances/"+ref.ExternalID+"/snapshots", &items); err != nil {
		return nil, err
	}
	out := make([]plugin.Snapshot, 0, len(items))
	for _, it := range items {
		if it.ID == "" {
			continue
		}
		desc := it.Name
		if it.Description != "" {
			desc += " - " + it.Description
		}
		if it.Status != "" && it.Status != "ready" {
			desc = strings.TrimSpace(desc + "（" + it.Status + "）")
		}
		out = append(out, plugin.Snapshot{Name: it.ID, Description: desc, CreatedAt: parseRFC3339(it.CreatedAt)})
	}
	return out, nil
}

func (p *pvecloudPlugin) CreateSnapshot(ctx context.Context, ref plugin.ResourceRef, name, description string) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" {
		name = "snap-" + time.Now().Format("20060102-1504")
	}
	return p.post(ctx, "/api/v1/instances/"+ref.ExternalID+"/snapshots", map[string]any{"name": name, "description": description})
}

func (p *pvecloudPlugin) DeleteSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	if err := pvecloudCheckID(name); err != nil {
		return fmt.Errorf("pvecloud: 快照标识非法 %q", name)
	}
	_, err := p.call(ctx, http.MethodDelete, "/api/v1/instances/"+ref.ExternalID+"/snapshots/"+name, nil, "")
	return err
}

func (p *pvecloudPlugin) RollbackSnapshot(ctx context.Context, ref plugin.ResourceRef, name string) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	if err := pvecloudCheckID(name); err != nil {
		return fmt.Errorf("pvecloud: 快照标识非法 %q", name)
	}
	return p.post(ctx, "/api/v1/instances/"+ref.ExternalID+"/snapshots/"+name+"/restore", nil)
}

// ---------- 备份 ----------

type pvBackup struct {
	ID         string `json:"id"`
	InstanceID string `json:"instanceId"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
}

func (p *pvecloudPlugin) ListBackups(ctx context.Context, ref plugin.ResourceRef) ([]plugin.Backup, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return nil, err
	}
	var items []pvBackup
	if err := p.get(ctx, "/api/v1/backups?instanceId="+url.QueryEscape(ref.ExternalID)+"&page=1&pageSize=100", &items); err != nil {
		return nil, err
	}
	out := make([]plugin.Backup, 0, len(items))
	for _, it := range items {
		if it.ID == "" || (it.InstanceID != "" && it.InstanceID != ref.ExternalID) {
			continue
		}
		note := it.Name
		if it.Status != "" && it.Status != "ready" {
			note = strings.TrimSpace(note + "（" + it.Status + "）")
		}
		out = append(out, plugin.Backup{ID: it.ID, SizeBytes: it.Size, CreatedAt: parseRFC3339(it.CreatedAt), Note: note})
	}
	return out, nil
}

func (p *pvecloudPlugin) CreateBackup(ctx context.Context, ref plugin.ResourceRef) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	return p.post(ctx, "/api/v1/backups", map[string]any{
		"instanceId": ref.ExternalID,
		"name":       "backup-" + orDefault(ref.InstanceNo, ref.ExternalID) + "-" + time.Now().Format("20060102-1504"),
	})
}

func (p *pvecloudPlugin) RestoreBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	if err := pvecloudCheckID(backupID); err != nil {
		return fmt.Errorf("pvecloud: 备份标识非法 %q", backupID)
	}
	return p.post(ctx, "/api/v1/backups/"+backupID+"/restore", nil)
}

func (p *pvecloudPlugin) DeleteBackup(ctx context.Context, ref plugin.ResourceRef, backupID string) error {
	if err := pvecloudCheckID(backupID); err != nil {
		return fmt.Errorf("pvecloud: 备份标识非法 %q", backupID)
	}
	_, err := p.call(ctx, http.MethodDelete, "/api/v1/backups/"+backupID, nil, "")
	return err
}

// ---------- 防火墙（安全策略）----------
//
// pve-cloud 的安全策略挂在 VPC 上（policy.vpcId），规则 {direction ingress|egress, protocol, sourceCidr,
// destCidr, portRange, action allow|deny, priority}。经典网络实例没有 VPC，判不支持。
// 映射：每台实例一条名为 sg-<InstanceNo> 的策略；平台 FirewallRule.Pos = 规则在列表里的序号（从 1 起）；
// 增删都是把整份规则 PUT 回去（上游 Update 带 rules 时整体替换）。

type pvSecurityPolicy struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	VpcID    string `json:"vpcId"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
}

type pvSecurityRule struct {
	Direction  string `json:"direction"`
	Protocol   string `json:"protocol"`
	SourceCIDR string `json:"sourceCidr"`
	DestCIDR   string `json:"destCidr"`
	PortRange  string `json:"portRange"`
	Action     string `json:"action"`
	Priority   int    `json:"priority"`
}

func pvPolicyName(ref plugin.ResourceRef) string {
	return "sg-" + orDefault(ref.InstanceNo, ref.ExternalID)
}

// securityPolicy 找实例专属策略；createIfMissing 时没有就在实例的 VPC 下建一条空策略。
func (p *pvecloudPlugin) securityPolicy(ctx context.Context, ref plugin.ResourceRef, createIfMissing bool) (*pvSecurityPolicy, []pvSecurityRule, error) {
	inst, err := p.instance(ctx, ref.ExternalID)
	if err != nil {
		return nil, nil, err
	}
	if inst.VpcID == "" {
		return nil, nil, errors.New("pvecloud: 经典网络实例没有 VPC，不支持安全策略")
	}
	var policies []pvSecurityPolicy
	if err := p.get(ctx, "/api/v1/security-policies?vpcId="+url.QueryEscape(inst.VpcID)+"&page=1&pageSize=200", &policies); err != nil {
		return nil, nil, err
	}
	want := pvPolicyName(ref)
	var pol *pvSecurityPolicy
	for i := range policies {
		if policies[i].Name == want {
			pol = &policies[i]
			break
		}
	}
	if pol == nil {
		if !createIfMissing {
			return nil, nil, nil
		}
		var cr struct {
			ID string `json:"securityPolicyId"`
		}
		if err := p.postInto(ctx, http.MethodPost, "/api/v1/security-policies", map[string]any{
			"name": want, "description": "由紫薇 IDC 业务管理系统自动创建", "vpcId": inst.VpcID, "priority": 100, "rules": []pvSecurityRule{},
		}, "", &cr); err != nil {
			return nil, nil, err
		}
		if cr.ID == "" {
			return nil, nil, errors.New("pvecloud: 创建安全策略未返回 id")
		}
		return &pvSecurityPolicy{ID: cr.ID, Name: want, VpcID: inst.VpcID, Priority: 100, Enabled: true}, nil, nil
	}
	var detail struct {
		Policy pvSecurityPolicy `json:"policy"`
		Rules  []pvSecurityRule `json:"rules"`
	}
	if err := p.get(ctx, "/api/v1/security-policies/"+pol.ID, &detail); err != nil {
		return nil, nil, err
	}
	if detail.Policy.ID != "" {
		*pol = detail.Policy
	}
	return pol, detail.Rules, nil
}

func (p *pvecloudPlugin) putPolicyRules(ctx context.Context, pol *pvSecurityPolicy, rules []pvSecurityRule) error {
	if rules == nil {
		rules = []pvSecurityRule{}
	}
	_, err := p.call(ctx, http.MethodPut, "/api/v1/security-policies/"+pol.ID, map[string]any{
		"name": pol.Name, "priority": pol.Priority, "rules": rules,
	}, "")
	return err
}

func (p *pvecloudPlugin) ListFirewallRules(ctx context.Context, ref plugin.ResourceRef) ([]plugin.FirewallRule, error) {
	pol, rules, err := p.securityPolicy(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	if pol == nil {
		return []plugin.FirewallRule{}, nil
	}
	out := make([]plugin.FirewallRule, 0, len(rules))
	for i, r := range rules {
		typ := "in"
		if strings.EqualFold(r.Direction, "egress") {
			typ = "out"
		}
		action := "ACCEPT"
		if strings.EqualFold(r.Action, "deny") {
			action = "DROP"
		}
		proto := strings.ToLower(r.Protocol)
		if proto == "all" || proto == "any" {
			proto = ""
		}
		out = append(out, plugin.FirewallRule{
			Pos: i + 1, Enable: pol.Enabled, Type: typ, Action: action, Proto: proto,
			Source: r.SourceCIDR, Dest: r.DestCIDR, DPort: r.PortRange,
			Comment: fmt.Sprintf("priority %d", r.Priority),
		})
	}
	return out, nil
}

func (p *pvecloudPlugin) AddFirewallRule(ctx context.Context, ref plugin.ResourceRef, rule plugin.FirewallRule) error {
	pol, rules, err := p.securityPolicy(ctx, ref, true)
	if err != nil {
		return err
	}
	direction := "ingress"
	if strings.EqualFold(rule.Type, "out") {
		direction = "egress"
	}
	action := "allow"
	if strings.EqualFold(rule.Action, "DROP") || strings.EqualFold(rule.Action, "REJECT") {
		action = "deny"
	}
	proto := strings.ToLower(strings.TrimSpace(rule.Proto))
	if proto == "" {
		proto = "all"
	}
	rules = append(rules, pvSecurityRule{
		Direction: direction, Protocol: proto, Action: action,
		SourceCIDR: orDefault(rule.Source, "0.0.0.0/0"), DestCIDR: rule.Dest, PortRange: rule.DPort,
		Priority: 100 + len(rules),
	})
	return p.putPolicyRules(ctx, pol, rules)
}

func (p *pvecloudPlugin) DeleteFirewallRule(ctx context.Context, ref plugin.ResourceRef, pos int) error {
	pol, rules, err := p.securityPolicy(ctx, ref, false)
	if err != nil {
		return err
	}
	if pol == nil || pos <= 0 || pos > len(rules) {
		return fmt.Errorf("pvecloud: 规则序号 %d 不存在", pos)
	}
	rules = append(rules[:pos-1], rules[pos:]...)
	return p.putPolicyRules(ctx, pol, rules)
}

// ---------- 历史曲线 ----------

// MetricsHistory GET /instances/{id}/rrddata?timeframe=（PVE rrddata 原样：cpu 0-1，mem/maxmem 字节，net/disk B/s）。
func (p *pvecloudPlugin) MetricsHistory(ctx context.Context, ref plugin.ResourceRef, timeframe string) ([]plugin.MetricPoint, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return nil, err
	}
	switch timeframe {
	case plugin.TimeframeHour, plugin.TimeframeDay, plugin.TimeframeWeek, plugin.TimeframeMonth, plugin.TimeframeYear:
	default:
		timeframe = plugin.TimeframeHour
	}
	var items []struct {
		Time      float64 `json:"time"`
		CPU       float64 `json:"cpu"`
		Mem       float64 `json:"mem"`
		MaxMem    float64 `json:"maxmem"`
		NetIn     float64 `json:"netin"`
		NetOut    float64 `json:"netout"`
		DiskRead  float64 `json:"diskread"`
		DiskWrite float64 `json:"diskwrite"`
	}
	if err := p.get(ctx, "/api/v1/instances/"+ref.ExternalID+"/rrddata?timeframe="+timeframe, &items); err != nil {
		return nil, err
	}
	out := make([]plugin.MetricPoint, 0, len(items))
	for _, it := range items {
		if it.Time <= 0 {
			continue
		}
		out = append(out, plugin.MetricPoint{
			Time: int64(it.Time), CPU: it.CPU * 100,
			MemUsed: int64(it.Mem), MemTotal: int64(it.MaxMem),
			NetIn: it.NetIn, NetOut: it.NetOut, DiskRead: it.DiskRead, DiskWrite: it.DiskWrite,
		})
	}
	return out, nil
}

// ---------- 控制台 ----------

// ConsoleTarget 实现 plugin.WebConsoleProvider：
//
// pve-cloud 的 GET /instances/{id}/vnc-ws 只认 query 里的 **JWT**（不认 API Key 头），
// 所以先用 API Key 走 SSO 两段式换一张归属用户的 JWT（sso-token → sso-exchange），
// 再把 ws(s)://<base>/api/v1/instances/{id}/vnc-ws?token=<JWT> 交给平台代理。
// 上游握手声明 binary 子协议；VNC 口令取 GET /instances/{id}/console 的 ticket（是否被 RFB
// 认证接受待真机核对——pve-cloud 的 ws 代理在拨 PVE 时会自己再签一张 vncticket）。
func (p *pvecloudPlugin) ConsoleTarget(ctx context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return nil, err
	}
	token, err := p.userJWT(ctx, ref)
	if err != nil {
		return nil, err
	}
	base, err := p.baseURL()
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, errors.New("pvecloud: base_url 非法")
	}
	scheme := "wss"
	if u.Scheme == "http" {
		scheme = "ws"
	}
	target := &plugin.ConsoleTarget{
		URL:          scheme + "://" + u.Host + strings.TrimRight(u.Path, "/") + "/api/v1/instances/" + ref.ExternalID + "/vnc-ws?token=" + url.QueryEscape(token),
		Header:       http.Header{"X-API-Key": {strings.TrimSpace(p.cfg()["api_key"])}},
		Subprotocols: []string{"binary"},
		InsecureTLS:  p.insecureTLS(),
		Title:        "PVE Cloud " + orDefault(ref.InstanceNo, ref.ExternalID),
		TTLSeconds:   60,
	}
	var con struct {
		Ticket string `json:"ticket"`
		Port   int    `json:"port"`
	}
	if err := p.get(ctx, "/api/v1/instances/"+ref.ExternalID+"/console", &con); err == nil && con.Ticket != "" {
		target.Password = con.Ticket
	}
	return target, nil
}

// parseRFC3339 上游时间（RFC3339，可能带纳秒/时区）→ Unix 秒；解析不了返回 0。
func parseRFC3339(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix()
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n > 1e12 {
			n /= 1000
		}
		return n
	}
	return 0
}
