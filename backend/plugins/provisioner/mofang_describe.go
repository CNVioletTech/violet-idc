package provisioner

// 魔方云：管理端第四批能力 —— 拉取主机信息 / 异步开通进度。
//
//   - Describe          GET clouds/{id}（主 IP / 系统账号 / 密码 / 端口 / 系统 / 节点）
//                       + GET clouds/{id}/status（电源态）
//   - ProvisionProgress 创建是异步的（返回 taskid），status 还是 task/operating 就没就绪。

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

var _ plugin.InstanceDescriber = (*mofangPlugin)(nil)
var _ plugin.ProvisionPoller = (*mofangPlugin)(nil)

// mofangPowerFromStatus 魔方云 status → 电源态。
func mofangPowerFromStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "on", "running":
		return plugin.PowerOn
	case "off", "stopped", "suspend", "suspended":
		return plugin.PowerOff
	case "paused", "wait_reboot":
		return plugin.PowerPaused
	case "rescue":
		return plugin.PowerRescue
	case "task", "cold_migrate", "hot_migrate", "operating":
		return plugin.PowerOperating
	case "":
		return plugin.PowerUnknown
	}
	return plugin.PowerUnknown
}

// rawStatus GET clouds/{id}/status → (status, task)。
func (p *mofangPlugin) rawStatus(ctx context.Context, extID string) (status, task string, err error) {
	data, code, err := p.httpDo(ctx, http.MethodGet, "v1/clouds/"+extID+"/status", nil)
	if err != nil {
		return "", "", err
	}
	if code < 200 || code >= 300 {
		return "", "", fmt.Errorf("mofang status failed: http %d %s", code, truncate(data))
	}
	var sr struct {
		Status string `json:"status"`
		Task   string `json:"task"`
	}
	_ = sonic.Unmarshal(data, &sr)
	if sr.Status == "" {
		// 兼容外层再套一层 data
		var wrap struct {
			Data struct {
				Status string `json:"status"`
				Task   string `json:"task"`
			} `json:"data"`
		}
		_ = sonic.Unmarshal(data, &wrap)
		sr.Status, sr.Task = wrap.Data.Status, wrap.Data.Task
	}
	return sr.Status, sr.Task, nil
}

// Describe 实现 plugin.InstanceDescriber。
func (p *mofangPlugin) Describe(ctx context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	detail := p.detail(ctx, ref.ExternalID)
	if detail == nil {
		return nil, fmt.Errorf("mofang detail %s: 拉取失败", ref.ExternalID)
	}
	info := &plugin.InstanceInfo{PowerStatus: plugin.PowerUnknown, Access: map[string]any{}, Raw: map[string]any{}}
	if ip := anyToStr(firstNonEmpty(detail, "mainip", "main_ip")); ip != "" {
		info.Access[plugin.AccessMainIP] = ip
	}
	if u := anyToStr(firstNonEmpty(detail, "osuser", "username")); u != "" {
		info.Access[plugin.AccessUsername] = u
	}
	if pw := anyToStr(firstNonEmpty(detail, "rootpassword", "password")); pw != "" {
		info.Access[plugin.AccessPassword] = pw
	}
	if port := int(anyToFloat(detail["port"])); port > 0 {
		info.Access[plugin.AccessPort] = port
	}
	if hn := anyToStr(firstNonEmpty(detail, "hostname", "name")); hn != "" {
		info.Access[plugin.AccessHostname] = hn
	}
	if osName := strings.TrimSuffix(anyToStr(firstNonEmpty(detail, "os_name", "image_name", "os")), ".qcow2"); osName != "" {
		info.OSName = osName
		info.Access[plugin.AccessOSName] = osName
	}
	info.CPU = int(anyToFloat(detail["cpu"]))
	// 魔方云详情里 memory 是 GB（创建时传的是 MB，但回显是 GB，实测 1G 机器回 1）
	if mem := anyToFloat(detail["memory"]); mem > 0 && mem < 512 {
		info.MemoryMB = int(mem * 1024)
	} else {
		info.MemoryMB = int(mem)
	}
	info.DiskGB = int(anyToFloat(firstNonEmpty(detail, "system_disk_size", "disk")))
	info.Node = anyToStr(firstNonEmpty(detail, "node_name", "node"))
	for _, k := range []string{"area", "area_name", "node_id", "image_id", "security_group", "network_type", "status", "expire_time"} {
		if v, ok := detail[k]; ok && v != nil {
			info.Raw[k] = v
		}
	}
	if st, task, err := p.rawStatus(ctx, ref.ExternalID); err == nil {
		info.PowerStatus = mofangPowerFromStatus(st)
		if task != "" {
			info.Raw["task"] = task
		}
	} else if st := anyToStr(detail["status"]); st != "" {
		info.PowerStatus = mofangPowerFromStatus(st)
	}
	return info, nil
}

// ProvisionProgress 实现 plugin.ProvisionPoller：status 仍是 task/operating（或还有进行中的 task）就没就绪。
func (p *mofangPlugin) ProvisionProgress(ctx context.Context, ref plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	st, task, err := p.rawStatus(ctx, ref.ExternalID)
	if err != nil {
		return false, nil, err
	}
	if mofangPowerFromStatus(st) == plugin.PowerOperating || task != "" {
		return false, nil, nil
	}
	if mofangStatus(st) == "terminated" {
		return false, nil, fmt.Errorf("mofang: 实例 %s 已被回收", ref.ExternalID)
	}
	info, err := p.Describe(ctx, ref)
	if err != nil {
		// 就绪但详情暂时拉不到：先算就绪，信息由后续同步补
		return true, nil, nil
	}
	return true, info, nil
}
