// 手写实体（无 proto 源）：开放 API 调用日志。
//
// 此前只在 api_keys 上记一个 last_used_at。下游说「我调了但没生效」的时候
// 这个字段什么都证明不了：调的哪个接口、传了什么、上游回了什么，全不知道。
// 平台侧也看不到谁在调、调多少、成交多少。
//
// 只记元信息不记请求体：请求体里可能有下游客户的信息，留档就是多一份泄露面；
// 排查用状态码 + 业务码 + 耗时通常够了，真要看内容去看订单本身。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ApiCallLog 开放 API 调用日志
type ApiCallLog struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 密钥ID
	ApiKeyId int64 `db:"api_key_id" json:"api_key_id" orm:"api_key_id"`
	// 密钥标识（key_id，冗余一份：密钥删了日志还要能看出是谁）
	KeyCode string `db:"key_code" json:"key_code" orm:"key_code"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// HTTP 方法
	Method string `db:"method" json:"method" orm:"method"`
	// 请求路径（不含查询串）
	Path string `db:"path" json:"path" orm:"path"`
	// HTTP 状态码
	StatusCode int32 `db:"status_code" json:"status_code" orm:"status_code"`
	// 业务码（响应体里的 code；解析不出为 0）
	BizCode int32 `db:"biz_code" json:"biz_code" orm:"biz_code"`
	// 耗时（毫秒）
	DurationMs int32 `db:"duration_ms" json:"duration_ms" orm:"duration_ms"`
	// 调用方 IP
	ClientIp string `db:"client_ip" json:"client_ip" orm:"client_ip"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for ApiCallLog
func (*ApiCallLog) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "api_call_logs",
		Schema:  "public",
		Comment: "开放API调用日志",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "api_key_id", Type: "bigint", Comment: "密钥ID", NotNull: true, Default: "0"},
			{Name: "key_code", Type: "varchar(64)", Comment: "密钥标识", NotNull: true, Default: "''"},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true, Default: "0"},
			{Name: "method", Type: "varchar(8)", Comment: "HTTP方法", NotNull: true, Default: "''"},
			{Name: "path", Type: "varchar(255)", Comment: "请求路径", NotNull: true, Default: "''"},
			{Name: "status_code", Type: "integer", Comment: "HTTP状态码", NotNull: true, Default: "0"},
			{Name: "biz_code", Type: "integer", Comment: "业务码", NotNull: true, Default: "0"},
			{Name: "duration_ms", Type: "integer", Comment: "耗时(ms)", NotNull: true, Default: "0"},
			{Name: "client_ip", Type: "varchar(64)", Comment: "调用方IP", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 按 key 看调用历史、按时间清理，都走这条
			{Name: "idx_api_call_logs_key_time", Columns: []string{"api_key_id", "created_at"}, Unique: false, Method: "btree"},
			{Name: "idx_api_call_logs_tenant_time", Columns: []string{"tenant_id", "created_at"}, Unique: false, Method: "btree"},
		},
	}
}
