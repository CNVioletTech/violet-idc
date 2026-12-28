package provisioner

// Proxmox VE：L1/L2 补齐 —— 硬电源、重置密码、救援系统、平台代理的 noVNC 控制台。
//
//   - HardPowerOperator   hard_stop → status/stop（直接断电），hard_reboot → status/reset
//   - PasswordResetter    优先 qemu-guest-agent set-user-password（立即生效，需客户机装 agent）；
//                         agent 不可用时退回 cloud-init cipassword（下次启动生效）
//   - RescueOperator      挂载配置里的 rescue_iso 到光驱，改启动顺序光驱优先并 reset；
//                         退出时卸载 ISO、恢复启动顺序并 reset
//   - WebConsoleProvider  POST vncproxy {websocket:1} 换 ticket/port，
//                         上游 wss://<pve>/api2/json/nodes/{node}/qemu/{vmid}/vncwebsocket?port&vncticket，
//                         认证头由平台代理带，浏览器只拿到 vncticket 作 VNC 口令

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

var (
	_ plugin.HardPowerOperator  = (*proxmoxPlugin)(nil)
	_ plugin.PasswordSetter     = (*proxmoxPlugin)(nil)
	_ plugin.RescueOperator     = (*proxmoxPlugin)(nil)
	_ plugin.WebConsoleProvider = (*proxmoxPlugin)(nil)
)

// SupportsHardPower 实现 plugin.HardPowerOperator。
func (*proxmoxPlugin) SupportsHardPower() bool { return true }

// powerVerb 电源动作 → PVE status 子路径（含硬动作）。
func pvePowerVerb(action string) (string, error) {
	switch action {
	case plugin.PowerStart:
		return "start", nil
	case plugin.PowerStop:
		return "shutdown", nil
	case plugin.PowerReboot:
		return "reboot", nil
	case plugin.PowerHardStop:
		return "stop", nil
	case plugin.PowerHardReboot:
		return "reset", nil
	}
	return "", fmt.Errorf("proxmox: 不支持的电源动作 %q", action)
}

func (p *proxmoxPlugin) ciUser() string {
	return orDefault(strings.TrimSpace(p.cfg()["ci_user"]), "root")
}

// ResetPassword 实现 plugin.PasswordResetter。
func (p *proxmoxPlugin) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	password, err := randPassword()
	if err != nil {
		return "", err
	}
	return p.SetPassword(ctx, ref, password)
}

// SetPassword 实现 plugin.PasswordSetter。
func (p *proxmoxPlugin) SetPassword(ctx context.Context, ref plugin.ResourceRef, password string) (string, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return "", err
	}
	user := p.ciUser()
	// 1. qemu-guest-agent：立即生效
	_, agentErr := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/agent/set-user-password",
		url.Values{"username": {user}, "password": {password}, "crypted": {"0"}})
	if agentErr == nil {
		return password, nil
	}
	// 2. 退回 cloud-init：写 cipassword，客户机下次启动由 cloud-init 应用
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
		url.Values{"cipassword": {password}, "ciuser": {user}}); err != nil {
		return "", fmt.Errorf("proxmox reset password: agent 不可用(%v)，写 cloud-init 也失败: %w", agentErr, err)
	}
	// 密码已下发但要重启才生效：仍返回密码（这是本次下发的值），调用方文案里已提示重装/重启
	return password, nil
}

// rescueISO 配置里的救援 ISO；为空表示该接入点没开放救援。
func (p *proxmoxPlugin) rescueISO() string {
	return strings.TrimSpace(p.cfg()["rescue_iso"])
}

// EnterRescue 实现 plugin.RescueOperator：挂救援 ISO → 光驱优先引导 → reset。
// 救援环境的口令由 ISO 自己决定（SystemRescue 默认 root 无口令），这里返回空串。
func (p *proxmoxPlugin) EnterRescue(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	iso := p.rescueISO()
	if iso == "" {
		return "", errors.New("proxmox: 接入点未配置 rescue_iso，无法进入救援系统")
	}
	node, vmid, err := splitRef(ref)
	if err != nil {
		return "", err
	}
	if err := p.mountISO(ctx, ref, iso); err != nil {
		return "", err
	}
	bootOrder := "order=" + p.isoDrive() + ";" + orDefault(p.cfg()["disk_device"], "scsi0")
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
		url.Values{"boot": {bootOrder}}); err != nil {
		return "", fmt.Errorf("proxmox rescue: set boot order: %w", err)
	}
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/reset", url.Values{}); err != nil {
		// 关机状态下 reset 会失败，改 start
		if _, err2 := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/start", url.Values{}); err2 != nil {
			return "", fmt.Errorf("proxmox rescue: reboot into rescue: %w", err)
		}
	}
	return "", nil
}

// ExitRescue 实现 plugin.RescueOperator：卸载 ISO → 恢复硬盘引导 → reset。
func (p *proxmoxPlugin) ExitRescue(ctx context.Context, ref plugin.ResourceRef) error {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return err
	}
	if err := p.DetachISO(ctx, ref); err != nil {
		return err
	}
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/config",
		url.Values{"boot": {"order=" + orDefault(p.cfg()["disk_device"], "scsi0")}}); err != nil {
		return fmt.Errorf("proxmox rescue exit: restore boot order: %w", err)
	}
	if _, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/reset", url.Values{}); err != nil {
		if _, err2 := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/status/start", url.Values{}); err2 != nil {
			return fmt.Errorf("proxmox rescue exit: reboot: %w", err)
		}
	}
	return nil
}

// ConsoleTarget 实现 plugin.WebConsoleProvider。
func (p *proxmoxPlugin) ConsoleTarget(ctx context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	data, err := p.pveDo(ctx, http.MethodPost, "nodes/"+node+"/qemu/"+vmid+"/vncproxy",
		url.Values{"websocket": {"1"}})
	if err != nil {
		return nil, fmt.Errorf("proxmox vncproxy: %w", err)
	}
	var vp struct {
		Ticket string `json:"ticket"`
		Port   any    `json:"port"`
	}
	if err := sonic.Unmarshal(data, &vp); err != nil || vp.Ticket == "" {
		return nil, fmt.Errorf("proxmox vncproxy: 响应缺 ticket: %s", truncate(data))
	}
	port := anyToStr(vp.Port)
	cfg := p.cfg()
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(cfg["api_url"]), "/"))
	if err != nil || base.Host == "" {
		return nil, errors.New("proxmox: api_url 非法")
	}
	scheme := "wss"
	if base.Scheme == "http" {
		scheme = "ws"
	}
	q := url.Values{"port": {port}, "vncticket": {vp.Ticket}}
	target := &plugin.ConsoleTarget{
		URL:          scheme + "://" + base.Host + "/api2/json/nodes/" + url.PathEscape(node) + "/qemu/" + vmid + "/vncwebsocket?" + q.Encode(),
		Header:       http.Header{"Authorization": {"PVEAPIToken=" + cfg["token_id"] + "=" + cfg["token_secret"]}},
		Subprotocols: []string{"binary"},
		InsecureTLS:  strings.EqualFold(strings.TrimSpace(cfg["insecure_tls"]), "yes"),
		Password:     vp.Ticket,
		Title:        "VM " + vmid + " @ " + node,
		TTLSeconds:   60,
	}
	return target, nil
}
