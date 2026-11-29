// 手写实体（无 proto 源）：工单附件。
//
// 文件放在存储的 private/tickets/ 下（/uploads 静态服务对 private/ 一律 404），
// 只能经带权限校验的下载接口读：客户只能看自己租户（受限子账号只能看自己提的）工单的附件，
// 管理员要有工单详情的权限点。上传后先是"待绑定"，新建工单 / 回复时按 ID 绑上去；
// 绑定时校验上传人，别人的附件 ID 填进来没用。
//
// ticket_replies.attachments 里存的是绑定那一刻的展示快照（id/name/size/mime/kind），
// 权限以本表为准。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 附件状态
const (
	TicketAttachmentPending int16 = 0 // 已上传、还没挂到工单上
	TicketAttachmentBound   int16 = 1 // 已挂到工单正文或某条回复
)

// TicketAttachment entity
type TicketAttachment struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 所属租户（管理员上传的待绑定附件为 0，绑定时填工单的租户）
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 工单ID（0 = 还没绑定）
	TicketId int64 `db:"ticket_id" json:"ticket_id" orm:"ticket_id"`
	// 回复ID（0 = 工单正文）
	ReplyId int64 `db:"reply_id" json:"reply_id" orm:"reply_id"`
	// 上传方：user / admin
	UploaderType string `db:"uploader_type" json:"uploader_type" orm:"uploader_type"`
	// 上传人ID
	UploaderId int64 `db:"uploader_id" json:"uploader_id" orm:"uploader_id"`
	// 原始文件名
	FileName string `db:"file_name" json:"file_name" orm:"file_name"`
	// 存储键（private/tickets/...）
	StorageKey string `db:"storage_key" json:"-" orm:"storage_key"`
	// 大小（字节）
	Size int64 `db:"size" json:"size" orm:"size"`
	// MIME（服务端判定，不信客户端）
	Mime string `db:"mime" json:"mime" orm:"mime"`
	// image / file
	Kind string `db:"kind" json:"kind" orm:"kind"`
	// 状态：0 待绑定 1 已绑定
	Status int16 `db:"status" json:"status" orm:"status"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 绑定时间 【可空】
	BoundAt types.ZeroNullJsonTime `db:"bound_at" json:"bound_at,omitempty" orm:"bound_at"`
}

// TableMeta returns the table metadata for TicketAttachment
func (*TicketAttachment) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "ticket_attachments",
		Schema:  "public",
		Comment: "工单附件",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "所属租户", NotNull: true, Default: "0"},
			{Name: "ticket_id", Type: "bigint", Comment: "工单ID", NotNull: true, Default: "0"},
			{Name: "reply_id", Type: "bigint", Comment: "回复ID", NotNull: true, Default: "0"},
			{Name: "uploader_type", Type: "varchar(8)", Comment: "上传方", NotNull: true},
			{Name: "uploader_id", Type: "bigint", Comment: "上传人ID", NotNull: true},
			{Name: "file_name", Type: "varchar(255)", Comment: "原始文件名", NotNull: true},
			{Name: "storage_key", Type: "varchar(512)", Comment: "存储键", NotNull: true},
			{Name: "size", Type: "bigint", Comment: "大小", NotNull: true, Default: "0"},
			{Name: "mime", Type: "varchar(128)", Comment: "MIME", NotNull: true, Default: "''"},
			{Name: "kind", Type: "varchar(8)", Comment: "image/file", NotNull: true, Default: "'file'"},
			{Name: "status", Type: "smallint", Comment: "0待绑定 1已绑定", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "bound_at", Type: "timestamptz", Comment: "绑定时间", NotNull: false},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_ticket_attachments_ticket", Columns: []string{"ticket_id", "reply_id"}, Method: "btree"},
			{Name: "idx_ticket_attachments_uploader", Columns: []string{"uploader_type", "uploader_id", "status"}, Method: "btree"},
		},
	}
}
