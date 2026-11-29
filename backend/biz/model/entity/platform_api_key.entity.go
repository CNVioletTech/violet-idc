// 手写实体（无 proto 源）：平台级只读 API Key 与它的调用日志。
//
// 和代理商的 api_keys 是两套：那套挂在代理商租户下、按代理商身份下单进货；
// 这套由平台管理员在后台生成，不属于任何租户，只能读平台级的汇总数据
// （渠道码、渠道统计），按 scopes 授权。两边的 Key 互相调不了对方的接口——
// 鉴权中间件各查各的表（biz/middleware/platform_key_auth.go）。
//
// secret 和 api_keys 一样明文落库：HMAC 验签要用原文，存哈希就验不了签。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// PlatformApiKey 平台级只读 API Key
type PlatformApiKey struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// Key ID（公开标识，pk_ 开头，和代理商的 ak_ 区分）
	KeyId string `db:"key_id" json:"key_id" orm:"key_id"`
	// HMAC 密钥（只在创建时下发一次）
	Secret string `db:"secret" json:"-" orm:"secret"`
	// 名称/用途（如「紫薇获客」）
	Name string `db:"name" json:"name" orm:"name"`
	// 权限范围（JSON 字符串数组，如 ["channel:read","stats:read"]）
	Scopes types.ANY `db:"scopes" json:"scopes" orm:"scopes"`
	// 每分钟最大请求数，0 = 默认 60
	RateLimit int `db:"rate_limit" json:"rate_limit" orm:"rate_limit"`
	// 状态: 1启用 2已吊销（吊销不可恢复，要用就新建一把）
	Status int16 `db:"status" json:"status" orm:"status"`
	// 创建人（admins.id）
	CreatedBy  int64                  `db:"created_by" json:"created_by" orm:"created_by"`
	LastUsedAt types.ZeroNullJsonTime `db:"last_used_at" json:"last_used_at,omitempty" orm:"last_used_at"`
	RevokedAt  types.ZeroNullJsonTime `db:"revoked_at" json:"revoked_at,omitempty" orm:"revoked_at"`
	CreatedAt  types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt  types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for PlatformApiKey
func (*PlatformApiKey) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "platform_api_keys",
		Schema:  "public",
		Comment: "平台级只读API密钥",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "key_id", Type: "varchar(64)", Comment: "Key ID", NotNull: true},
			{Name: "secret", Type: "varchar(128)", Comment: "HMAC密钥", NotNull: true},
			{Name: "name", Type: "varchar(64)", Comment: "名称", NotNull: true, Default: "''"},
			{Name: "scopes", Type: "jsonb", Comment: "权限范围", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "rate_limit", Type: "integer", Comment: "每分钟请求上限(0=默认60)", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 2已吊销", NotNull: true, Default: "1"},
			{Name: "created_by", Type: "bigint", Comment: "创建人管理员ID", NotNull: true, Default: "0"},
			{Name: "last_used_at", Type: "timestamptz", Comment: "最后使用时间", NotNull: false},
			{Name: "revoked_at", Type: "timestamptz", Comment: "吊销时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uq_platform_api_keys_key_id", Columns: []string{"key_id"}, Unique: true, Method: "btree"},
		},
	}
}

// PlatformApiCallLog 平台级 API 调用日志（只记元信息，不记请求/响应体）
type PlatformApiCallLog struct {
	Id         int64  `db:"id" json:"id" orm:"id,auto,pk"`
	KeyId      int64  `db:"key_id" json:"key_id" orm:"key_id"`
	KeyCode    string `db:"key_code" json:"key_code" orm:"key_code"`
	Method     string `db:"method" json:"method" orm:"method"`
	Path       string `db:"path" json:"path" orm:"path"`
	StatusCode int32  `db:"status_code" json:"status_code" orm:"status_code"`
	// 拒绝原因（invalid_api_key / scope_denied / rate_limited …），成功为空
	Error      string         `db:"error" json:"error" orm:"error"`
	DurationMs int32          `db:"duration_ms" json:"duration_ms" orm:"duration_ms"`
	ClientIp   string         `db:"client_ip" json:"client_ip" orm:"client_ip"`
	CreatedAt  types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for PlatformApiCallLog
func (*PlatformApiCallLog) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "platform_api_call_logs",
		Schema:  "public",
		Comment: "平台级API调用日志",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "key_id", Type: "bigint", Comment: "密钥ID", NotNull: true, Default: "0"},
			{Name: "key_code", Type: "varchar(64)", Comment: "密钥标识", NotNull: true, Default: "''"},
			{Name: "method", Type: "varchar(8)", Comment: "HTTP方法", NotNull: true, Default: "''"},
			{Name: "path", Type: "varchar(255)", Comment: "请求路径", NotNull: true, Default: "''"},
			{Name: "status_code", Type: "integer", Comment: "HTTP状态码", NotNull: true, Default: "0"},
			{Name: "error", Type: "varchar(64)", Comment: "拒绝原因", NotNull: true, Default: "''"},
			{Name: "duration_ms", Type: "integer", Comment: "耗时(ms)", NotNull: true, Default: "0"},
			{Name: "client_ip", Type: "varchar(64)", Comment: "调用方IP", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_platform_api_call_logs_key_time", Columns: []string{"key_id", "created_at"}, Unique: false, Method: "btree"},
		},
	}
}
