// 手写实体（无 proto 源）：商品的规格组合规则（后台「组合规则」，魔方云叫「高级规则」）。
// 一行一条：当 when_clauses 全部满足时，then_clauses 限制的规格只能 / 不能取哪些值。
// 子句结构见 pkg/specrule.Clause；按规格 code + 值引用，不引用选项 id（同步上游时选项 id 会变）。
//
// source=upstream 的行由「同步上游规格 / 同步上游」整批重建，后台只读；
// source=manual 的是运营手配的，同步不动它。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// SpecRule entity
type SpecRule struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 所属商品ID
	ProductId int64 `db:"product_id" json:"product_id" orm:"product_id"`
	// 来源：manual 手配 / upstream 上游同步
	Source string `db:"source" json:"source" orm:"source"`
	// 上游规则编号（来源为 upstream 时，便于对照上游后台） 【可空】
	UpstreamRef zeronull.Text `db:"upstream_ref" json:"upstream_ref,omitempty" orm:"upstream_ref"`
	// 条件子句（全部满足才命中）
	WhenClauses types.ANY `db:"when_clauses" json:"when_clauses" orm:"when_clauses"`
	// 限制子句（同一规格的多个子句满足任一即可）
	ThenClauses types.ANY `db:"then_clauses" json:"then_clauses" orm:"then_clauses"`
	// 备注 【可空】
	Remark zeronull.Text `db:"remark" json:"remark,omitempty" orm:"remark"`
	// 排序
	SortOrder int `db:"sort_order" json:"sort_order" orm:"sort_order"`
	// 状态：1 启用 2 停用
	Status int16 `db:"status" json:"status" orm:"status"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for SpecRule
func (*SpecRule) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "spec_rules",
		Schema:  "public",
		Comment: "商品规格组合规则",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "product_id", Type: "bigint", Comment: "所属商品ID", NotNull: true},
			{Name: "source", Type: "varchar(16)", Comment: "来源: manual 手配 / upstream 上游同步", NotNull: true, Default: "'manual'"},
			{Name: "upstream_ref", Type: "varchar(64)", Comment: "上游规则编号", NotNull: false},
			{Name: "when_clauses", Type: "jsonb", Comment: "条件子句（全部满足才命中）", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "then_clauses", Type: "jsonb", Comment: "限制子句（同一规格的多个子句满足任一即可）", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "remark", Type: "varchar(255)", Comment: "备注", NotNull: false},
			{Name: "sort_order", Type: "integer", Comment: "排序", NotNull: false, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 2停用", NotNull: false, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_spec_rules_product", Columns: []string{"product_id"}, Unique: false, Method: "btree"},
		},
		ForeignKeys: []migrate.ForeignKeyMeta{
			{Column: "product_id", ForeignTable: "products", ForeignColumn: "id", OnDelete: "CASCADE", OnUpdate: "NO ACTION"},
		},
	}
}
