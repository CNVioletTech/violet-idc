package plugin

import "context"

// 本文件定义 provisioner 的三个进阶端用户能力（快照/备份/防火墙）与控制台
// 契约。全部为可选接口：未实现的渠道调用方返回"该渠道不支持此功能"。
// 与 PowerOperator 一样属客户日常运维动作，不改变本地计费状态。

// Snapshot 一个磁盘快照。
type Snapshot struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   int64  `json:"created_at"`     // Unix 秒，0=未知
	Current     bool   `json:"current"`        // 是否为当前运行点
	Disk        string `json:"disk,omitempty"` // 磁盘名（渠道给了才有，如老财务的 disk_name）
}

// SnapshotOperator 快照能力。
type SnapshotOperator interface {
	ListSnapshots(ctx context.Context, ref ResourceRef) ([]Snapshot, error)
	CreateSnapshot(ctx context.Context, ref ResourceRef, name, description string) error
	DeleteSnapshot(ctx context.Context, ref ResourceRef, name string) error
	// RollbackSnapshot 回滚会丢弃快照点之后的全部数据，调用方需二次确认
	RollbackSnapshot(ctx context.Context, ref ResourceRef, name string) error
}

// Backup 一个整机备份。
type Backup struct {
	ID        string `json:"id"` // 渠道侧备份标识（PVE=volid）
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt int64  `json:"created_at"`
	Note      string `json:"note"`
	Disk      string `json:"disk,omitempty"` // 磁盘名（渠道给了才有）
}

// BackupOperator 备份能力。
type BackupOperator interface {
	ListBackups(ctx context.Context, ref ResourceRef) ([]Backup, error)
	CreateBackup(ctx context.Context, ref ResourceRef) error
	// RestoreBackup 恢复会覆盖当前磁盘，调用方需二次确认
	RestoreBackup(ctx context.Context, ref ResourceRef, backupID string) error
	DeleteBackup(ctx context.Context, ref ResourceRef, backupID string) error
}

// 能被 FeatureGate 关掉的能力名。
const (
	FeatureSnapshot = "snapshot"
	FeatureBackup   = "backup"
)

// FeatureGate 可选：插件实现了某个可选能力的接口，但这一版关着（上游缺数据做不成，等上游补齐再开）。
// 关着的能力平台按「没实现」处理：/capabilities 里为 false，对应接口回「该渠道不支持此功能」。
// 只用在「实现代码要留着、以后改一下开关就能打开」的场合；本来就做不了的能力直接别实现接口。
// 2.6.1：老魔方财务的快照 / 备份（API 令牌拿不到建快照要的磁盘 id）。
type FeatureGate interface {
	FeatureOff(feature string) bool
}

// FeatureOff 插件 p 是不是把 feature 关了（没实现 FeatureGate = 全开）。
func FeatureOff(p any, feature string) bool {
	g, ok := p.(FeatureGate)
	return ok && g.FeatureOff(feature)
}

// BackupNoteCreator 可选：创建备份时带备注（老财务的建备份表单有「名称 / 备注」）。
// 没实现的渠道走 BackupOperator.CreateBackup，备注忽略。
type BackupNoteCreator interface {
	CreateBackupWithNote(ctx context.Context, ref ResourceRef, note string) error
}

// SnapshotCreateGate 可选：渠道眼下能不能建快照 / 备份。
// 返回空串 = 能建；否则是给客户看的原因（前端据此隐藏「创建」按钮，列表 / 回滚 / 删除照常）。
// 典型场景：老财务建快照要传磁盘 id，而磁盘 id 只能从上游页面片段里解析，拿不到就建不了。
type SnapshotCreateGate interface {
	CreateBlockedReason(ctx context.Context, ref ResourceRef) string
}

// FirewallRule 一条防火墙规则。
type FirewallRule struct {
	Pos     int    `json:"pos"`     // 规则位置（删除用）
	Enable  bool   `json:"enable"`  // 是否启用
	Type    string `json:"type"`    // in / out
	Action  string `json:"action"`  // ACCEPT / DROP / REJECT
	Proto   string `json:"proto"`   // tcp / udp / icmp / 空=全部
	Source  string `json:"source"`  // 源地址/网段，空=任意
	Dest    string `json:"dest"`    // 目标地址，空=任意
	DPort   string `json:"dport"`   // 目标端口（如 22 或 8000:9000）
	Comment string `json:"comment"` // 备注
}

// FirewallOperator 防火墙能力。
type FirewallOperator interface {
	ListFirewallRules(ctx context.Context, ref ResourceRef) ([]FirewallRule, error)
	AddFirewallRule(ctx context.Context, ref ResourceRef, rule FirewallRule) error
	DeleteFirewallRule(ctx context.Context, ref ResourceRef, pos int) error
}

// ConsoleProvider 控制台能力：返回可在浏览器打开的控制台地址
// （第三方面板的 noVNC/xterm 会话 URL 等）。
type ConsoleProvider interface {
	ConsoleURL(ctx context.Context, ref ResourceRef) (string, error)
}
