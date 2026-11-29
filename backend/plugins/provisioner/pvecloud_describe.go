package provisioner

// PVE Cloud：管理端第四批能力 —— 拉取主机信息 / 异步开通进度。
//
//   - Describe          GET /instances/{id}（publicIp / publicIps / name / 系统 / 节点 / 规格 / 密码）
//   - ProvisionProgress 创建是异步的（POST /instances 回 taskId，落在主机行 raw.taskid）：
//                       GET /tasks/{taskId} success 即就绪、failed/cancelled 报错（带上游原话）；
//                       拿不到 taskid 时退回按实例 status 判断（creating=未就绪，error=失败）。

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.InstanceDescriber = (*pvecloudPlugin)(nil)
var _ plugin.ProvisionPoller = (*pvecloudPlugin)(nil)

// pvecloudPower VM 状态 → 电源态。
func pvecloudPower(inst *pvInstance) string {
	if inst.RescueMode {
		return plugin.PowerRescue
	}
	switch strings.ToLower(strings.TrimSpace(inst.Status)) {
	case "running":
		return plugin.PowerOn
	case "stopped", "deleted":
		return plugin.PowerOff
	case "suspended", "paused":
		return plugin.PowerPaused
	case "creating", "deleting":
		return plugin.PowerOperating
	}
	return plugin.PowerUnknown
}

// Describe 实现 plugin.InstanceDescriber。
func (p *pvecloudPlugin) Describe(ctx context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	inst, err := p.instance(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	return p.describeInstance(ctx, inst)
}

// describeInstance 把上游实例对象翻成平台的 InstanceInfo。
func (p *pvecloudPlugin) describeInstance(ctx context.Context, inst *pvInstance) (*plugin.InstanceInfo, error) {
	info := &plugin.InstanceInfo{PowerStatus: pvecloudPower(inst), Access: map[string]any{}, Raw: map[string]any{}}
	mainIP := strings.TrimSpace(inst.PublicIP)
	if mainIP == "" && len(inst.PublicIPs) > 0 {
		mainIP = strings.TrimSpace(inst.PublicIPs[0])
	}
	if mainIP == "" {
		mainIP = strings.TrimSpace(inst.PrivateIP)
	}
	if mainIP != "" {
		info.Access[plugin.AccessMainIP] = mainIP
	}
	var extra []string
	for _, ip := range inst.PublicIPs {
		if ip = strings.TrimSpace(ip); ip != "" && ip != mainIP {
			extra = append(extra, ip)
		}
	}
	if len(extra) > 0 {
		info.Access[plugin.AccessIPs] = extra
	}
	if inst.Name != "" {
		info.Access[plugin.AccessHostname] = inst.Name
	}
	windows := false
	if img := p.imageByID(ctx, inst.OSTemplate); img != nil {
		info.OSName = img.Name
		windows = img.isWindows()
	} else if inst.OSTemplate != "" {
		info.OSName = inst.OSTemplate
		windows = strings.Contains(strings.ToLower(inst.OSTemplate), "win")
	}
	if info.OSName != "" {
		info.Access[plugin.AccessOSName] = info.OSName
	}
	user, port := "root", 22
	if windows {
		user, port = "Administrator", 3389
	}
	if inst.RemotePortMode == "nat" && inst.NatRemotePort > 0 {
		port = inst.NatRemotePort
	} else if inst.RemotePort > 0 {
		port = inst.RemotePort
	}
	info.Access[plugin.AccessUsername] = user
	info.Access[plugin.AccessPort] = port
	if pw := strings.TrimSpace(inst.Password); pw != "" {
		info.Access[plugin.AccessPassword] = pw
	}
	info.CPU = inst.CPU
	info.MemoryMB = int(inst.Memory)
	info.DiskGB = int(inst.Disk)
	info.Node = orDefault(inst.NodeName, inst.Node)
	info.Raw["node_id"] = inst.Node
	info.Raw["vmid"] = inst.PveVMID
	info.Raw["instance_type"] = inst.Type
	info.Raw["network_type"] = inst.NetworkType
	info.Raw["vm_status"] = inst.Status
	info.Raw["billing_state"] = inst.billingState()
	if inst.PrivateIP != "" {
		info.Raw["private_ip"] = inst.PrivateIP
	}
	if inst.VpcID != "" {
		info.Raw["vpc_id"] = inst.VpcID
	}
	if inst.Bandwidth > 0 {
		info.Raw["bandwidth"] = inst.Bandwidth
	}
	if inst.RemotePortMode != "" {
		info.Raw["remote_port_mode"] = inst.RemotePortMode
	}
	if inst.SuspendedAt != nil && *inst.SuspendedAt != "" {
		info.Raw["suspended_at"] = *inst.SuspendedAt
	}
	if inst.TerminatedAt != nil && *inst.TerminatedAt != "" {
		info.Raw["terminated_at"] = *inst.TerminatedAt
	}
	if inst.PurgeAfter != nil && *inst.PurgeAfter != "" {
		info.Raw["purge_after"] = *inst.PurgeAfter
	}
	if inst.OwnerName != "" {
		info.Raw["owner"] = inst.OwnerName
	}
	return info, nil
}

// getTask GET /api/v1/tasks/{id}。
func (p *pvecloudPlugin) getTask(ctx context.Context, taskID string) (*pvTask, error) {
	if err := pvecloudCheckID(taskID); err != nil {
		return nil, err
	}
	var t pvTask
	if err := p.get(ctx, "/api/v1/tasks/"+taskID, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// ProvisionProgress 实现 plugin.ProvisionPoller。
func (p *pvecloudPlugin) ProvisionProgress(ctx context.Context, ref plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	return p.progressWithTask(ctx, ref, p.hostRawString(ctx, ref.InstanceID, "taskid"))
}

// progressWithTask 有 taskid 看任务，没有看实例状态。任务 success 后再拉一次详情补 IP。
func (p *pvecloudPlugin) progressWithTask(ctx context.Context, ref plugin.ResourceRef, taskID string) (bool, *plugin.InstanceInfo, error) {
	if taskID != "" {
		t, err := p.getTask(ctx, taskID)
		if err != nil {
			if pvErrStatus(err) != http.StatusNotFound {
				return false, nil, err
			}
			// 任务记录没了（被清理）：退回按实例状态判断
		} else {
			switch strings.ToLower(t.Status) {
			case "success":
				return p.readyInfo(ctx, ref)
			case "failed", "cancelled":
				reason := firstNonBlank(t.Error, t.Message, t.Status)
				return false, nil, fmt.Errorf("pvecloud: 开通任务 %s %s: %s", taskID, t.Status, reason)
			default:
				return false, nil, nil
			}
		}
	}
	inst, err := p.instance(ctx, ref.ExternalID)
	if err != nil {
		return false, nil, err
	}
	switch strings.ToLower(inst.Status) {
	case "creating", "":
		return false, nil, nil
	case "error":
		return false, nil, fmt.Errorf("pvecloud: 实例 %s 开通失败（status=error）", ref.ExternalID)
	case "deleted", "deleting":
		return false, nil, fmt.Errorf("pvecloud: 实例 %s 已被删除", ref.ExternalID)
	}
	info, derr := p.describeInstance(ctx, inst)
	if derr != nil {
		return true, nil, nil
	}
	return true, info, nil
}

func (p *pvecloudPlugin) readyInfo(ctx context.Context, ref plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	info, err := p.Describe(ctx, ref)
	if err != nil {
		// 就绪但详情暂时拉不到：先算就绪，信息由后续同步补
		return true, nil, nil
	}
	return true, info, nil
}
