// 实例进阶自助运维（快照/备份/防火墙/控制台）：薄封装——解析接入点绑定的
// provisioner、能力探测、限额校验，具体动作全部由插件执行。
//
// 限额来自实例 specs（下单规格带入，运营可改）：
//
//	snapshot_limit 快照上限（默认 3，0=禁用快照）
//	backup_limit   备份上限（默认 3，0=禁用备份）
package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// boundPlugin 解析实例的接入点绑定插件（active 状态才允许操作）。
func boundPlugin(ctx context.Context, si *entity.ServiceInstance) (plugin.ProvisionerPlugin, plugin.ResourceRef, int) {
	if !operable(ctx, si) {
		return nil, plugin.ResourceRef{}, code.VMNotRunnable
	}
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return nil, plugin.ResourceRef{}, code.VMNotProvisioned
	}
	// 已经开出来的实例上的操作（重装、救援、快照、控制台…）不看授权（Q71，只挡新开通）
	pp, enabled := globals.ProvisionerPluginForExisting(ctx, name, endpointID)
	if !enabled {
		return nil, plugin.ResourceRef{}, code.VMNotProvisioned
	}
	return pp, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID}, code.Success
}

// snapshotOperator / backupOperator 渠道的快照 / 备份能力。渠道声明了接口、但这一版关着（plugin.FeatureGate，
// 2.6.1 老魔方财务）按没实现算：/capabilities 为 false，接口回 VMFeatureUnsupported。
func snapshotOperator(pp plugin.ProvisionerPlugin) (plugin.SnapshotOperator, bool) {
	op, ok := pp.(plugin.SnapshotOperator)
	if !ok || plugin.FeatureOff(pp, plugin.FeatureSnapshot) {
		return nil, false
	}
	return op, true
}

func backupOperator(pp plugin.ProvisionerPlugin) (plugin.BackupOperator, bool) {
	op, ok := pp.(plugin.BackupOperator)
	if !ok || plugin.FeatureOff(pp, plugin.FeatureBackup) {
		return nil, false
	}
	return op, true
}

// specLimit 从实例 specs 取限额（缺省 def；显式 0 = 禁用）。
func specLimit(si *entity.ServiceInstance, key string, def int) int {
	if m, ok := any(si.Specs).(map[string]any); ok {
		if v, has := m[key]; has {
			return int(anyToInt64(v))
		}
	}
	return def
}

// ---- 快照 ----

func ListVMSnapshots(ctx context.Context, si *entity.ServiceInstance) ([]plugin.Snapshot, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	op, ok := snapshotOperator(pp)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := op.ListSnapshots(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list snapshots si=%d: %v", si.Id, err)
		return nil, code.VMPowerFailed
	}
	return list, code.Success
}

func CreateVMSnapshot(ctx context.Context, si *entity.ServiceInstance, name, description string) int {
	// 说明和备份备注同一口径：去首尾空白后最多 100 个字（所有渠道，2.6.1 #110 和前端对齐）
	description, fits := NormalizeCustomerNote(description)
	if !fits {
		return code.VMNoteTooLong
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := snapshotOperator(pp)
	if !ok {
		return code.VMFeatureUnsupported
	}
	limit := specLimit(si, "snapshot_limit", 3)
	if limit <= 0 {
		return code.VMFeatureUnsupported
	}
	// 限额校验必须 fail-closed：列举失败时不能"当作没有快照"继续建，
	// 否则渠道抖一下用户就能无限建。
	existing, err := op.ListSnapshots(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list snapshots for quota si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	if len(existing) >= limit {
		return code.VMSnapshotLimit
	}
	if err := op.CreateSnapshot(ctx, ref, name, description); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: create snapshot si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// assertSnapshotOwned 校验 name 在本实例自己的快照清单里：编号由前端传入，各渠道多半是全站统一编号，
// 不核对就会动到别的机器。清单读不出来按拒绝处理。
func assertSnapshotOwned(ctx context.Context, op plugin.SnapshotOperator, ref plugin.ResourceRef, si *entity.ServiceInstance, name string) int {
	if name == "" {
		return code.InvalidRequest
	}
	list, err := op.ListSnapshots(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list snapshots for ownership check si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	for _, s := range list {
		if s.Name == name {
			return code.Success
		}
	}
	hlog.CtxWarnf(ctx, "vmextras: snapshot %q not owned by si=%d", name, si.Id)
	return code.VMSnapshotNotFound
}

// assertFirewallRuleOwned 校验 pos 在本实例自己的防火墙规则清单里，口径同 assertSnapshotOwned。
func assertFirewallRuleOwned(ctx context.Context, op plugin.FirewallOperator, ref plugin.ResourceRef, si *entity.ServiceInstance, pos int) int {
	list, err := op.ListFirewallRules(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list firewall for ownership check si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	for _, r := range list {
		if r.Pos == pos {
			return code.Success
		}
	}
	hlog.CtxWarnf(ctx, "vmextras: firewall rule %d not owned by si=%d", pos, si.Id)
	return code.VMFirewallRuleNotFound
}

func DeleteVMSnapshot(ctx context.Context, si *entity.ServiceInstance, name string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := snapshotOperator(pp)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if ret := assertSnapshotOwned(ctx, op, ref, si, name); ret != code.Success {
		return ret
	}
	if err := op.DeleteSnapshot(ctx, ref, name); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: delete snapshot si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

func RollbackVMSnapshot(ctx context.Context, si *entity.ServiceInstance, name string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := snapshotOperator(pp)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if ret := assertSnapshotOwned(ctx, op, ref, si, name); ret != code.Success {
		return ret
	}
	if err := op.RollbackSnapshot(ctx, ref, name); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: rollback snapshot si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	hlog.CtxWarnf(ctx, "vmextras: si=%d rolled back to snapshot %q", si.Id, name)
	return code.Success
}

// ---- 备份 ----

func ListVMBackups(ctx context.Context, si *entity.ServiceInstance) ([]plugin.Backup, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	op, ok := backupOperator(pp)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := op.ListBackups(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list backups si=%d: %v", si.Id, err)
		return nil, code.VMPowerFailed
	}
	return list, code.Success
}

func CreateVMBackup(ctx context.Context, si *entity.ServiceInstance) int {
	return CreateVMBackupNote(ctx, si, "")
}

// CreateVMBackupNote 建备份，带备注（渠道实现了 plugin.BackupNoteCreator 才带给上游，否则忽略备注）。
func CreateVMBackupNote(ctx context.Context, si *entity.ServiceInstance, note string) int {
	note, fits := NormalizeCustomerNote(note)
	if !fits {
		return code.VMNoteTooLong
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := backupOperator(pp)
	if !ok {
		return code.VMFeatureUnsupported
	}
	limit := specLimit(si, "backup_limit", 3)
	if limit <= 0 {
		return code.VMFeatureUnsupported
	}
	// 同快照：列举失败一律拒绝，不再 fail-open
	existing, err := op.ListBackups(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list backups for quota si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	if len(existing) >= limit {
		return code.VMBackupLimit
	}
	create := func() error { return op.CreateBackup(ctx, ref) }
	if nc, ok := pp.(plugin.BackupNoteCreator); ok && note != "" {
		create = func() error { return nc.CreateBackupWithNote(ctx, ref, note) }
	}
	if err := create(); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: create backup si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// VMCreateGate 眼下能不能建快照 / 备份（渠道实现了 plugin.SnapshotCreateGate 才可能是 false）。
// hint 是给客户看的原因（2.6.1 #110 B1：老财务拿不到磁盘 id 时不能建）。渠道解析失败时不拦，交给创建接口报错。
func VMCreateGate(ctx context.Context, si *entity.ServiceInstance) (ok bool, hint string) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return true, ""
	}
	g, has := pp.(plugin.SnapshotCreateGate)
	if !has {
		return true, ""
	}
	if reason := g.CreateBlockedReason(ctx, ref); reason != "" {
		return false, reason
	}
	return true, ""
}

// assertBackupOwned 校验 backupID 属于本实例：拉一次本实例备份列表做精确匹配。
// 列举失败一律拒绝（fail-closed）——宁可让用户重试，也不能凭用户给的 ID 直接动手。
func assertBackupOwned(ctx context.Context, op plugin.BackupOperator, ref plugin.ResourceRef, si *entity.ServiceInstance, backupID string) int {
	if backupID == "" {
		return code.InvalidRequest
	}
	list, err := op.ListBackups(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list backups for ownership check si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	for _, b := range list {
		if b.ID == backupID {
			return code.Success
		}
	}
	hlog.CtxWarnf(ctx, "vmextras: backup %q not owned by si=%d", backupID, si.Id)
	return code.VMBackupNotFound
}

func RestoreVMBackup(ctx context.Context, si *entity.ServiceInstance, backupID string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := backupOperator(pp)
	if !ok {
		return code.VMFeatureUnsupported
	}
	// 归属校验：backupID 由前端传入，必须命中本实例的备份列表，
	// 否则可以拿别人实例的 volid 来恢复/删除。
	if ret := assertBackupOwned(ctx, op, ref, si, backupID); ret != code.Success {
		return ret
	}
	if err := op.RestoreBackup(ctx, ref, backupID); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: restore backup si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	hlog.CtxWarnf(ctx, "vmextras: si=%d restored from backup %q", si.Id, backupID)
	return code.Success
}

func DeleteVMBackup(ctx context.Context, si *entity.ServiceInstance, backupID string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := backupOperator(pp)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if ret := assertBackupOwned(ctx, op, ref, si, backupID); ret != code.Success {
		return ret
	}
	if err := op.DeleteBackup(ctx, ref, backupID); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: delete backup si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// ---- 防火墙 ----

func ListVMFirewallRules(ctx context.Context, si *entity.ServiceInstance) ([]plugin.FirewallRule, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	op, ok := pp.(plugin.FirewallOperator)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := op.ListFirewallRules(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list firewall si=%d: %v", si.Id, err)
		return nil, code.VMPowerFailed
	}
	return list, code.Success
}

func AddVMFirewallRule(ctx context.Context, si *entity.ServiceInstance, rule plugin.FirewallRule) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.FirewallOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if err := op.AddFirewallRule(ctx, ref, rule); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: add firewall rule si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

func DeleteVMFirewallRule(ctx context.Context, si *entity.ServiceInstance, pos int) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.FirewallOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if ret := assertFirewallRuleOwned(ctx, op, ref, si, pos); ret != code.Success {
		return ret
	}
	if err := op.DeleteFirewallRule(ctx, ref, pos); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: delete firewall rule si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// ---- 控制台 ----

func VMConsoleURL(ctx context.Context, si *entity.ServiceInstance) (string, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return "", ret
	}
	// 平台代理的 WebSocket 控制台优先（PVE 这类需要带认证头/在内网的渠道）
	if target, has, err := consoleTargetOf(ctx, pp, ref); has {
		if err != nil {
			noteChannelErr(ctx, err)
			hlog.CtxWarnf(ctx, "vmextras: console target si=%d: %v", si.Id, err)
			return "", code.VMPowerFailed
		}
		if target.PageURL != "" {
			return target.PageURL, code.Success
		}
		if target.Title == "" {
			target.Title = consoleURLFallbackTitle(si)
		}
		u, err := issueConsoleTicket(ctx, si, target)
		if err != nil {
			noteChannelErr(ctx, err)
			hlog.CtxWarnf(ctx, "vmextras: issue console ticket si=%d: %v", si.Id, err)
			return "", code.VMPowerFailed
		}
		return u, code.Success
	}
	cp, ok := pp.(plugin.ConsoleProvider)
	if !ok {
		return "", code.VMFeatureUnsupported
	}
	u, err := cp.ConsoleURL(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: console url si=%d: %v", si.Id, err)
		return "", code.VMPowerFailed
	}
	return u, code.Success
}
