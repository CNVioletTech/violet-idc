// 手写实体（无 proto 源）：租户通知偏好。
// 每租户一行，prefs 为 jsonb：{"email":true,"sms":false,"service.expiring":false,...}
// 键可以是渠道名或事件名，缺省视为开启（fail-open：没配置过 = 全收）。
// 运营侧机器人渠道（dingtalk/wecom/webhook）不受本表约束。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// TenantNotifyPref entity
type TenantNotifyPref struct {
	// 租户ID（主键，每租户一行）
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id,pk"`
	// 偏好开关（渠道名/事件名 → bool，缺省开启）
	Prefs types.ANY `db:"prefs" json:"prefs" orm:"prefs"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for TenantNotifyPref
func (*TenantNotifyPref) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_notify_prefs",
		Schema:  "public",
		Comment: "租户通知偏好",
		Columns: []migrate.ColumnMeta{
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true, IsPK: true},
			{Name: "prefs", Type: "jsonb", Comment: "偏好开关", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
