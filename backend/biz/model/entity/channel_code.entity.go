// 手写实体（无 proto 源）：渠道码与租户的渠道绑定。
//
// 渠道码属于「推广渠道」，不属于任何用户——和推广返佣（referrals，用户推广用户、
// 产生佣金）是两回事：渠道码不产生返佣、不建推广人关系，只回答「这个客户是从
// 哪个渠道来的」，并可以顺带发一张券。一个租户只绑一个渠道码，先填的算，绑了不能改。
//
// 用在哪：注册链接 ?ref=<渠道码>、下单 / 购物车结算的优惠券码框、「兑换优惠券」。
// 统计口径见 biz/service/channel_service/stats.go。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ChannelCode 渠道码
type ChannelCode struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 渠道码（存大写，匹配不分大小写；建好后不能改，免得统计口径前后对不上）
	Code string `db:"code" json:"code" orm:"code"`
	// 渠道名称（后台看板显示用，如「抖音私信」）
	Name string `db:"name" json:"name" orm:"name"`
	// 状态: 1启用 2停用。停用后不能再绑新租户，已绑的照常统计
	Status int16 `db:"status" json:"status" orm:"status"`
	// 绑码时自动发一张的优惠券模板，0 = 不发券
	CouponTemplateId int64 `db:"coupon_template_id" json:"coupon_template_id" orm:"coupon_template_id"`
	// 备注
	Remark string `db:"remark" json:"remark" orm:"remark"`
	// 创建人（admins.id）
	CreatedBy int64          `db:"created_by" json:"created_by" orm:"created_by"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ChannelCode
func (*ChannelCode) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "channel_codes",
		Schema:  "public",
		Comment: "渠道码",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "code", Type: "varchar(32)", Comment: "渠道码(大写)", NotNull: true},
			{Name: "name", Type: "varchar(64)", Comment: "渠道名称", NotNull: true, Default: "''"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 2停用", NotNull: true, Default: "1"},
			{Name: "coupon_template_id", Type: "bigint", Comment: "绑码发券模板ID 0不发", NotNull: true, Default: "0"},
			{Name: "remark", Type: "text", Comment: "备注", NotNull: true, Default: "''"},
			{Name: "created_by", Type: "bigint", Comment: "创建人管理员ID", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uq_channel_codes_code", Columns: []string{"code"}, Unique: true, Method: "btree"},
		},
	}
}

// ChannelBinding 租户 ↔ 渠道码绑定（一个租户一行，先到先得）
type ChannelBinding struct {
	Id       int64 `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// channel_codes.id
	ChannelCodeId int64 `db:"channel_code_id" json:"channel_code_id" orm:"channel_code_id"`
	// 绑定时的渠道码（冗余一份，排查用）
	Code string `db:"code" json:"code" orm:"code"`
	// 在哪填的: register 注册链接 / order 下单结算 / redeem 兑换优惠券
	Source string `db:"source" json:"source" orm:"source"`
	// 绑码时发的券（coupons.id），0 = 没发（码没挂模板 / 模板停用或发完）
	CouponId int64 `db:"coupon_id" json:"coupon_id" orm:"coupon_id"`
	// 绑定时间（统计里的「绑定日」）
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for ChannelBinding
func (*ChannelBinding) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "channel_bindings",
		Schema:  "public",
		Comment: "租户渠道码绑定",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "channel_code_id", Type: "bigint", Comment: "渠道码ID", NotNull: true},
			{Name: "code", Type: "varchar(32)", Comment: "绑定时的渠道码", NotNull: true, Default: "''"},
			{Name: "source", Type: "varchar(16)", Comment: "填码位置 register/order/redeem", NotNull: true, Default: "''"},
			{Name: "coupon_id", Type: "bigint", Comment: "绑码时发的券ID 0未发", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "绑定时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 一个租户只绑一个渠道码：唯一索引兜住并发的两次绑定
			{Name: "uq_channel_bindings_tenant", Columns: []string{"tenant_id"}, Unique: true, Method: "btree"},
			{Name: "idx_channel_bindings_code_time", Columns: []string{"channel_code_id", "created_at"}, Unique: false, Method: "btree"},
		},
	}
}
