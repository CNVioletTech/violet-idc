// 手写实体（无 proto 源）：开放供货 API 的事件回调。
//
// 下游系统凭 API Key 进货之后，需要知道货到没到——实例什么时候开通好、
// 什么时候因为欠费被暂停、什么时候快到期。没有回调，下游只能定时轮询
// /api/open/v1/instances，既慢又浪费两边的配额。
//
// 回调本身也签名（HMAC-SHA256，密钥独立于 API Key 的 secret），
// 下游才能确认这个 POST 真是上游发的，而不是别人伪造的。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// OemWebhook 下游回调地址
type OemWebhook struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 所属租户（下游代理商）
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 回调地址（必须 https，本地调试放行 http://127.0.0.1）
	Url string `db:"url" json:"url" orm:"url"`
	// 回调签名密钥（与 API Key 的 secret 分开：泄露一个不牵连另一个）
	Secret string `db:"secret" json:"secret" orm:"secret"`
	// 订阅的事件，逗号分隔；'*' 表示全部
	Events string `db:"events" json:"events" orm:"events"`
	// 是否启用
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 备注
	Remark string `db:"remark" json:"remark" orm:"remark"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for OemWebhook
func (*OemWebhook) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "oem_webhooks",
		Schema:  "public",
		Comment: "开放API事件回调地址",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "url", Type: "varchar(512)", Comment: "回调地址", NotNull: true},
			{Name: "secret", Type: "varchar(128)", Comment: "回调签名密钥", NotNull: true},
			{Name: "events", Type: "varchar(512)", Comment: "订阅事件", NotNull: true, Default: "'*'"},
			{Name: "enabled", Type: "boolean", Comment: "是否启用", NotNull: true, Default: "true"},
			{Name: "remark", Type: "varchar(255)", Comment: "备注", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_oem_webhooks_tenant", Columns: []string{"tenant_id"}, Unique: false, Method: "btree"},
		},
	}
}

// OemWebhookDelivery 回调投递记录
//
// 每条事件对每个订阅地址生成一行，投递失败按退避重试。
// 留档不只是为了重试：下游说「我没收到」时，这张表是唯一能对质的证据。
type OemWebhookDelivery struct {
	// 主键ID（同时是回调头里的 X-Smart-Delivery，下游据此去重）
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 回调地址ID
	WebhookId int64 `db:"webhook_id" json:"webhook_id" orm:"webhook_id"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 事件名
	Event string `db:"event" json:"event" orm:"event"`
	// 事件负载
	Payload types.ANY `db:"payload" json:"payload" orm:"payload"`
	// 状态: 0待投递 1成功 2失败(已放弃)
	Status int16 `db:"status" json:"status" orm:"status"`
	// 已尝试次数
	Attempts int32 `db:"attempts" json:"attempts" orm:"attempts"`
	// 下次重试时间
	NextRetryAt types.JsonTime `db:"next_retry_at" json:"next_retry_at" orm:"next_retry_at"`
	// 最近一次的 HTTP 状态码
	ResponseCode int32 `db:"response_code" json:"response_code" orm:"response_code"`
	// 最近一次的错误/响应摘要
	LastError string `db:"last_error" json:"last_error" orm:"last_error"`
	// 投递成功时间
	DeliveredAt types.ZeroNullJsonTime `db:"delivered_at" json:"delivered_at" orm:"delivered_at"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for OemWebhookDelivery
func (*OemWebhookDelivery) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "oem_webhook_deliveries",
		Schema:  "public",
		Comment: "开放API回调投递记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "webhook_id", Type: "bigint", Comment: "回调地址ID", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "event", Type: "varchar(64)", Comment: "事件名", NotNull: true},
			{Name: "payload", Type: "jsonb", Comment: "事件负载", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "status", Type: "smallint", Comment: "状态: 0待投递 1成功 2失败", NotNull: true, Default: "0"},
			{Name: "attempts", Type: "integer", Comment: "已尝试次数", NotNull: true, Default: "0"},
			{Name: "next_retry_at", Type: "timestamptz", Comment: "下次重试时间", NotNull: true, Default: "now()"},
			{Name: "response_code", Type: "integer", Comment: "HTTP状态码", NotNull: true, Default: "0"},
			{Name: "last_error", Type: "varchar(512)", Comment: "最近错误", NotNull: true, Default: "''"},
			{Name: "delivered_at", Type: "timestamptz", Comment: "投递成功时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 重试扫描走这条：只捞待投递且到点的
			{Name: "idx_oem_deliveries_pending", Columns: []string{"status", "next_retry_at"}, Unique: false, Method: "btree"},
			{Name: "idx_oem_deliveries_tenant", Columns: []string{"tenant_id", "id"}, Unique: false, Method: "btree"},
		},
	}
}
