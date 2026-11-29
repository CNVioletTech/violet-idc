// 手写实体（无 proto 源）：币种与汇率。
//
// 记账本位币恒为 CNY——asset_accounts / transaction_records / 出账引擎全部
// 只认人民币，这两张表不改变那个事实。外币的作用是「标价与收款」：
// 计价方案可以用 USD 标价，海外客户看到 USD、用 USD 付款，
// 但订单入账时按下单那一刻锁定的汇率折算成 CNY 记账。
//
// 汇率一律存「1 单位外币 = 多少 CNY」（quote → CNY），不存反向，
// 免得各处自己判断方向除错。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// Currency 币种字典
type Currency struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// ISO 4217 三字母代码（CNY/USD/HKD…）
	Code string `db:"code" json:"code" orm:"code"`
	// 中文名称
	Name string `db:"name" json:"name" orm:"name"`
	// 符号（¥ / $ / HK$）
	Symbol string `db:"symbol" json:"symbol" orm:"symbol"`
	// 小数位数：JPY 为 0，多数币种为 2
	Decimals int16 `db:"decimals" json:"decimals" orm:"decimals"`
	// 是否启用（停用后不再出现在标价与下单的可选项里）
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 排序
	Sort int32 `db:"sort" json:"sort" orm:"sort"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for Currency
func (*Currency) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "currencies",
		Schema:  "public",
		Comment: "币种字典",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "code", Type: "varchar(8)", Comment: "ISO 4217 代码", NotNull: true},
			{Name: "name", Type: "varchar(64)", Comment: "中文名称", NotNull: true},
			{Name: "symbol", Type: "varchar(8)", Comment: "符号", NotNull: true, Default: "''"},
			{Name: "decimals", Type: "smallint", Comment: "小数位数", NotNull: true, Default: "2"},
			{Name: "enabled", Type: "boolean", Comment: "是否启用", NotNull: true, Default: "true"},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_currencies_code", Columns: []string{"code"}, Unique: true, Method: "btree"},
		},
	}
}

// ExchangeRate 汇率（对本位币 CNY）
//
// 每次调整插一行新的，不原地改——订单锁的是下单当时的汇率，
// 历史行必须留着才能解释「这单当初为什么折算成这个数」。
type ExchangeRate struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 外币代码（CNY 自身不入表）
	Code string `db:"code" json:"code" orm:"code"`
	// 1 单位该币种 = 多少 CNY
	Rate string `db:"rate" json:"rate" orm:"rate"`
	// 来源: manual 手工录入 / api 接口同步
	Source string `db:"source" json:"source" orm:"source"`
	// 生效时间（取汇率 = 该币种 effective_at <= now 中最新的一行）
	EffectiveAt types.JsonTime `db:"effective_at" json:"effective_at" orm:"effective_at"`
	// 备注
	Remark string `db:"remark" json:"remark" orm:"remark"`
	// 操作人（手工录入时的管理员 ID）
	OperatorId int64 `db:"operator_id" json:"operator_id" orm:"operator_id"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for ExchangeRate
func (*ExchangeRate) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "exchange_rates",
		Schema:  "public",
		Comment: "汇率（对本位币 CNY）",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "code", Type: "varchar(8)", Comment: "外币代码", NotNull: true},
			{Name: "rate", Type: "numeric(20,8)", Comment: "1 外币 = N CNY", NotNull: true},
			{Name: "source", Type: "varchar(16)", Comment: "来源", NotNull: true, Default: "'manual'"},
			{Name: "effective_at", Type: "timestamptz", Comment: "生效时间", NotNull: true, Default: "now()"},
			{Name: "remark", Type: "varchar(255)", Comment: "备注", NotNull: true, Default: "''"},
			{Name: "operator_id", Type: "bigint", Comment: "操作人", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_exchange_rates_code_time", Columns: []string{"code", "effective_at"}, Unique: false, Method: "btree"},
		},
	}
}
