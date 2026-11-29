// 手写实体（无 proto 源）：通知模板。
//
// 邮件/短信各一套，按事件（notify_service 的 Event 键）挂载。
// 系统内置行（is_system=true）由 notify_service.EnsureDefaults 启动时补齐，
// 不可删除、只可改内容；管理员另建的行可自由增删，通过 notify_event_settings 绑定到事件。
//
// 占位符统一 {var} 单花括号（与 pkg/i18n/locales 的 notice.* 文案一致），
// 可用变量见 notify_service.Catalog()。短信 content 只是给运营看的参考文案，
// 真正发出的内容由阿里云侧按 template_code 渲染，变量透传自 Notice.Vars。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// NotifyTemplate entity
type NotifyTemplate struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,pk,auto"`
	// 渠道：email / sms
	Channel string `db:"channel" json:"channel" orm:"channel"`
	// 分类（与事件目录一致：product/invoice/ticket/account/notice/admin）
	Category string `db:"category" json:"category" orm:"category"`
	// 绑定事件键（自定义模板可为空，由发送设置绑定）
	Event string `db:"event" json:"event" orm:"event"`
	// 模板名称
	Name string `db:"name" json:"name" orm:"name"`
	// 邮件主题（短信不用）
	Subject string `db:"subject" json:"subject" orm:"subject"`
	// 正文（邮件 HTML；短信为参考文案）
	Content string `db:"content" json:"content" orm:"content"`
	// 渠道侧模板ID（阿里云短信模板码；邮件不用）
	TemplateCode string `db:"template_code" json:"template_code" orm:"template_code"`
	// 是否启用
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 系统内置（不可删）
	IsSystem bool `db:"is_system" json:"is_system" orm:"is_system"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for NotifyTemplate
func (*NotifyTemplate) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "notify_templates",
		Schema:  "public",
		Comment: "通知模板（邮件/短信）",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "channel", Type: "varchar(32)", Comment: "渠道 email/sms", NotNull: true},
			{Name: "category", Type: "varchar(32)", Comment: "分类", NotNull: true, Default: "''"},
			{Name: "event", Type: "varchar(64)", Comment: "绑定事件键", NotNull: true, Default: "''"},
			{Name: "name", Type: "varchar(128)", Comment: "模板名称", NotNull: true},
			{Name: "subject", Type: "varchar(255)", Comment: "邮件主题", NotNull: true, Default: "''"},
			{Name: "content", Type: "text", Comment: "正文", NotNull: true, Default: "''"},
			{Name: "template_code", Type: "varchar(64)", Comment: "渠道侧模板ID", NotNull: true, Default: "''"},
			{Name: "enabled", Type: "boolean", Comment: "是否启用", NotNull: true, Default: "true"},
			{Name: "is_system", Type: "boolean", Comment: "系统内置", NotNull: true, Default: "false"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_notify_templates_channel_event", Columns: []string{"channel", "event"}, Unique: false, Method: "btree"},
			{Name: "uq_notify_templates_system", Columns: []string{"channel", "event"}, Unique: true, Method: "btree", Where: "is_system"},
		},
	}
}
