// 手写实体（无 proto 源）：通知发送设置。
//
// (event, channel) 一行：该事件在该渠道用哪个模板、是否发送。
// 没有行 = 缺省行为（用该渠道下 enabled 的系统模板，没有则用调用方自带文案）。
// 是「管理员级」总开关，与租户自己的通知偏好（tenant_notify_prefs）叠加生效。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// NotifyEventSetting entity
type NotifyEventSetting struct {
	// 事件键
	Event string `db:"event" json:"event" orm:"event,pk"`
	// 渠道：email / sms
	Channel string `db:"channel" json:"channel" orm:"channel,pk"`
	// 使用的模板ID（0 = 缺省系统模板）
	TemplateId int64 `db:"template_id" json:"template_id" orm:"template_id"`
	// 是否发送
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for NotifyEventSetting
func (*NotifyEventSetting) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "notify_event_settings",
		Schema:  "public",
		Comment: "通知发送设置（事件×渠道）",
		Columns: []migrate.ColumnMeta{
			{Name: "event", Type: "varchar(64)", Comment: "事件键", NotNull: true, IsPK: true},
			{Name: "channel", Type: "varchar(32)", Comment: "渠道", NotNull: true, IsPK: true},
			{Name: "template_id", Type: "bigint", Comment: "模板ID", NotNull: true, Default: "0"},
			{Name: "enabled", Type: "boolean", Comment: "是否发送", NotNull: true, Default: "true"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
