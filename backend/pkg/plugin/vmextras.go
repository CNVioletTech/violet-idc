package plugin

import "context"

// 本文件定义 provisioner 的三个进阶端用户能力（快照/备份/防火墙）与控制台
// 契约。全部为可选接口：未实现的渠道调用方返回"该渠道不支持此功能"。
// 与 PowerOperator 一样属客户日常运维动作，不改变本地计费状态。

// Snapshot 一个磁盘快照。
type Snapshot struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   int64  `json:"created_at"` // Unix 秒，0=未知
	Current     bool   `json:"current"`    // 是否为当前运行点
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
}

// BackupOperator 备份能力。
type BackupOperator interface {
	ListBackups(ctx context.Context, ref ResourceRef) ([]Backup, error)
	CreateBackup(ctx context.Context, ref ResourceRef) error
	// RestoreBackup 恢复会覆盖当前磁盘，调用方需二次确认
	RestoreBackup(ctx context.Context, ref ResourceRef, backupID string) error
	DeleteBackup(ctx context.Context, ref ResourceRef, backupID string) error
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
