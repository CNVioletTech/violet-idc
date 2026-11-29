package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// LevelProductDiscount 等级的商品/分类专属折扣。
//
// 会员等级与代理等级各自只有一个默认折扣率，对所有商品一视同仁。
// 这张表按「等级 × 商品」或「等级 × 分类」覆盖默认值：
// 取值优先级 商品专属 > 所属分类 > 等级默认；discount=1 表示该商品不参与折扣。
type LevelProductDiscount struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 等级类型: 1会员等级(membership_levels.id) 2代理等级(reseller_levels.id)
	Kind int16 `db:"kind" json:"kind" orm:"kind"`
	// 等级ID
	LevelId int64 `db:"level_id" json:"level_id" orm:"level_id"`
	// 目标类型: 1商品 2分类
	TargetType int16 `db:"target_type" json:"target_type" orm:"target_type"`
	// 目标ID（商品ID或分类ID）
	TargetId int64 `db:"target_id" json:"target_id" orm:"target_id"`
	// 折扣率 (0,1]；1 表示不参与折扣
	Discount string `db:"discount" json:"discount" orm:"discount"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for LevelProductDiscount
func (*LevelProductDiscount) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "level_product_discounts",
		Schema:  "public",
		Comment: "等级的商品/分类专属折扣",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "kind", Type: "smallint", Comment: "等级类型: 1会员等级 2代理等级", NotNull: true},
			{Name: "level_id", Type: "bigint", Comment: "等级ID", NotNull: true},
			{Name: "target_type", Type: "smallint", Comment: "目标类型: 1商品 2分类", NotNull: true},
			{Name: "target_id", Type: "bigint", Comment: "目标ID", NotNull: true},
			{Name: "discount", Type: "numeric(5,4)", Comment: "折扣率 (0,1]", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_level_product_discounts", Columns: []string{"kind", "level_id", "target_type", "target_id"}, Unique: true, Method: "btree"},
		},
	}
}
