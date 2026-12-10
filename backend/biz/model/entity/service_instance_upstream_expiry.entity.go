// 手写实体（无 proto 源）：实例的上游到期时间（2.6.0.0 #10）。
//
// 与 service_instances 一对一，只有转售上游（魔方 V10、老魔方财务、Smart 对接 Smart）读到过上游到期日的实例
// 才有这一行。每次读到上游到期日（续费同步前读、「拉取信息」、定时主机同步、开通回来带的、查远端状态带的）都覆盖写，
// 后台实例列表的「上游到期」列、「上游先到期」筛选读它。
//
// 为什么另建表、不给 service_instances 加列：旧版本对 service_instances 有 RETURNING * + 严格按列名扫描，
// 多一列回滚就不安全（见 CLAUDE.md）。也不放 service_instance_hosts：那张表的写入是 upsert 补丁，
// 和这里「每次读到就整行覆盖 + 读取时间」的语义不一样，混在一起容易被主机补丁冲掉。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 上游到期是从哪读到的（service_instance_upstream_expiry.source）。
const (
	UpstreamExpiryFromRenewSync = "renew_sync" // 续费同步前先读上游到期日
	UpstreamExpiryFromPull      = "pull"       // 「拉取信息」、打开详情自动刷新、定时主机同步
	UpstreamExpiryFromProvision = "provision"  // 开通 / 开通进度查询回来带的
	UpstreamExpiryFromStatus    = "status"     // 查远端状态时带的
)

// ServiceInstanceUpstreamExpiry 实例的上游到期时间（1:1 service_instances）。
type ServiceInstanceUpstreamExpiry struct {
	ServiceInstanceId int64                  `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id,pk"`
	ExpiresAt         types.ZeroNullJsonTime `db:"expires_at" json:"expires_at" orm:"expires_at"`
	NoExpiry          bool                   `db:"no_expiry" json:"no_expiry" orm:"no_expiry"`
	Source            string                 `db:"source" json:"source" orm:"source"`
	ReadAt            types.JsonTime         `db:"read_at" json:"read_at" orm:"read_at"`
	CreatedAt         types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt         types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ServiceInstanceUpstreamExpiry
func (*ServiceInstanceUpstreamExpiry) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "service_instance_upstream_expiry",
		Schema:  "public",
		Comment: "实例的上游到期时间（最近一次读到的）",
		Columns: []migrate.ColumnMeta{
			{Name: "service_instance_id", Type: "bigint", Comment: "服务实例ID", NotNull: true, IsPK: true},
			{Name: "expires_at", Type: "timestamptz", Comment: "上游到期时间（上游不按到期管时为空）"},
			{Name: "no_expiry", Type: "boolean", Comment: "上游明确不按到期管（一次性/免费/后付费）", NotNull: true, Default: "false"},
			{Name: "source", Type: "varchar(16)", Comment: "从哪读到的：renew_sync/pull/provision/status", NotNull: true, Default: "''"},
			{Name: "read_at", Type: "timestamptz", Comment: "最近一次读到的时间", NotNull: true, Default: "now()"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
