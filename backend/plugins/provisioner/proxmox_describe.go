package provisioner

// Proxmox VE：管理端第四批能力 —— 拉取主机信息 / 面板直达。
//
//   - Describe  nodes/{node}/qemu/{vmid}/status/current（电源态/CPU/内存）
//               + /config（ciuser、ostype、name）+ ListIPs（cloud-init ipconfigN）。
//               PVE 开通时 cloud-init 还没分到 IP，所以主 IP 主要靠这里补。
//   - PanelURL  {api_url}/#v1:0:=qemu/{vmid} —— PVE Web UI 的 VM 直达锚点。

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

var _ plugin.InstanceDescriber = (*proxmoxPlugin)(nil)
var _ plugin.PanelLinker = (*proxmoxPlugin)(nil)

// pveOSName ostype 代码 → 可读系统族。
func pveOSName(ostype string) string {
	switch strings.ToLower(ostype) {
	case "l26":
		return "Linux"
	case "l24":
		return "Linux 2.4"
	case "win11":
		return "Windows 11"
	case "win10":
		return "Windows 10"
	case "win8":
		return "Windows 8"
	case "win7":
		return "Windows 7"
	case "w2k8":
		return "Windows Server 2008"
	case "wxp":
		return "Windows XP"
	case "solaris":
		return "Solaris"
	case "other":
		return ""
	}
	if strings.HasPrefix(strings.ToLower(ostype), "win") {
		return "Windows"
	}
	return ostype
}

// Describe 实现 plugin.InstanceDescriber。
func (p *proxmoxPlugin) Describe(ctx context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	node, vmid, err := splitRef(ref)
	if err != nil {
		return nil, err
	}
	info := &plugin.InstanceInfo{PowerStatus: plugin.PowerUnknown, Access: map[string]any{}, Raw: map[string]any{"node": node, "vmid": vmid}, Node: node}

	data, err := p.pveDo(ctx, http.MethodGet, "nodes/"+node+"/qemu/"+vmid+"/status/current", nil)
	if err != nil {
		return nil, err
	}
	var st map[string]any
	_ = sonic.Unmarshal(data, &st)
	switch anyToStr(st["status"]) {
	case "running":
		info.PowerStatus = plugin.PowerOn
		if anyToStr(st["qmpstatus"]) == "paused" {
			info.PowerStatus = plugin.PowerPaused
		}
	case "stopped":
		info.PowerStatus = plugin.PowerOff
	}
	info.CPU = int(anyToFloat(st["cpus"]))
	info.MemoryMB = int(anyToFloat(st["maxmem"]) / 1024 / 1024)
	if d := anyToFloat(st["maxdisk"]); d > 0 {
		info.DiskGB = int(d / 1024 / 1024 / 1024)
	}
	if up := anyToFloat(st["uptime"]); up > 0 {
		info.Raw["uptime"] = up
	}

	if conf, err := p.vmConfig(ctx, node, vmid); err == nil {
		user := anyToStr(conf["ciuser"])
		if user == "" {
			user = "root"
			if strings.HasPrefix(strings.ToLower(anyToStr(conf["ostype"])), "w") {
				user = "Administrator"
			}
		}
		info.Access[plugin.AccessUsername] = user
		if name := anyToStr(conf["name"]); name != "" {
			info.Access[plugin.AccessHostname] = name
		}
		if os := pveOSName(anyToStr(conf["ostype"])); os != "" {
			info.OSName = os
			info.Access[plugin.AccessOSName] = os
		}
		if strings.HasPrefix(strings.ToLower(anyToStr(conf["ostype"])), "w") {
			info.Access[plugin.AccessPort] = 3389
		} else {
			info.Access[plugin.AccessPort] = 22
		}
		for _, k := range []string{"ostype", "cores", "sockets", "memory", "agent", "boot"} {
			if v, ok := conf[k]; ok {
				info.Raw[k] = v
			}
		}
	}

	if ips, err := p.ListIPs(ctx, ref); err == nil {
		extra := []string{}
		v6 := []string{}
		for _, ip := range ips {
			if strings.Contains(ip.IP, ":") {
				v6 = append(v6, ip.IP)
				continue
			}
			if ip.Primary {
				info.Access[plugin.AccessMainIP] = ip.IP
				continue
			}
			extra = append(extra, ip.IP)
		}
		if len(extra) > 0 {
			info.Access[plugin.AccessIPs] = extra
		}
		if len(v6) > 0 {
			info.Access[plugin.AccessIPv6] = v6
		}
	}
	return info, nil
}

// PanelURL 实现 plugin.PanelLinker：PVE Web UI 的 VM 直达。
func (p *proxmoxPlugin) PanelURL(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	_, vmid, err := splitRef(ref)
	if err != nil {
		return "", err
	}
	base := strings.TrimRight(strings.TrimSpace(p.cfg()["api_url"]), "/")
	if base == "" {
		return "", nil
	}
	if _, err := strconv.Atoi(vmid); err != nil {
		return "", nil
	}
	return base + "/#v1:0:=qemu%2F" + vmid, nil
}
