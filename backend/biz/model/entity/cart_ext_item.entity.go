// 手写实体（无 proto 源）：购物车里的非商品行。
//
// 域名、企业邮箱这类业务有自己的表和履约，不是商品目录里的商品，但要进同一个购物车、
// 和云主机一起结算成一张订单。它们的车内条目放这张表：kind 决定由哪个业务包定价/结算
// （见 cart_service/ext_lines.go），payload 是该业务自己的字段。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// CartExtItem 购物车非商品行。
type CartExtItem struct {
	Id        int64          `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId  int64          `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	Kind      string         `db:"kind" json:"kind" orm:"kind"`
	DedupeKey string         `db:"dedupe_key" json:"-" orm:"dedupe_key"`
	Payload   types.ANY      `db:"payload" json:"payload" orm:"payload"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*CartExtItem) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "cart_ext_items", Schema: "public", Comment: "购物车非商品行（域名、企业邮箱…）",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "kind", Type: "varchar(32)", Comment: "业务类型（domain …）", NotNull: true},
			{Name: "dedupe_key", Type: "varchar(255)", Comment: "同类去重键（如域名），重复加车改为更新", NotNull: true, Default: "''"},
			{Name: "payload", Type: "jsonb", Comment: "业务字段", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_cart_ext_items_dedupe", Columns: []string{"tenant_id", "kind", "dedupe_key"}, Unique: true, Method: "btree"},
		},
	}
}
