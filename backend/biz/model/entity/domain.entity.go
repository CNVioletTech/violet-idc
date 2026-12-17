// 手写实体（无 proto 源）：域名业务。
//
// 域名是核心原生业务，有自己的表，不套「商品 + 服务实例」那一套；订单、支付、余额、
// 优惠券、站内信这些复用现有的。表之间的关系：
//
//	domain_suffixes            后缀与价格（每个后缀一个上游注册商）
//	domain_contacts            持有人信息模板（平台存一份资料，不存证件照）
//	domain_contact_registrars  模板在每个注册商的上游编号与实名审核状态
//	domain_names               客户的域名（不叫 domains：会和 information_schema.domains 撞名，
//	                           启动时 pgx 按名字预载表类型会把那个视图的类型也带进来，搞坏 name 类型的解码）
//	domain_order_items         订单里的域名行（orders.id 关联；一张订单可以同时有商品行）
//	domain_tasks               向上游提交的每一次操作（注册/续费/转入/赎回/改 DNS/过户），异步轮询
//	domain_settings            业务设置（默认加价规则、自动续费提前天数、外部插件确认记录…）
//
// 整个文件属于商业版功能，社区版用 build tag 剔除（见 internal/app/domain_module.go）。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 域名状态（domain_names.status）。
const (
	DomainStatusPending      = "pending"      // 已付款，等上游注册完成
	DomainStatusTransferring = "transferring" // 转入中
	DomainStatusActive       = "active"       // 正常
	DomainStatusExpired      = "expired"      // 已过期（续费宽限期内，可直接续费）
	DomainStatusRedemption   = "redemption"   // 赎回期（只能赎回）
	DomainStatusFailed       = "failed"       // 注册/转入失败（已退款）
	DomainStatusDeleted      = "deleted"      // 已删除（过了赎回期、或已转出）
)

// 域名订单行状态（domain_order_items.status）。
const (
	DomainItemUnpaid     = "unpaid"     // 订单未付款
	DomainItemQueued     = "queued"     // 已付款，等提交上游
	DomainItemProcessing = "processing" // 已提交上游，处理中
	DomainItemSuccess    = "success"    // 成功
	DomainItemFailed     = "failed"     // 失败（退款中 / 无需退款）
	DomainItemRefunded   = "refunded"   // 失败且已退回余额
	DomainItemSuspended  = "suspended"  // 上游余额不足等原因挂起，等管理员重试
	DomainItemCancelled  = "cancelled"  // 订单取消
)

// 域名动作（domain_order_items.action / domain_tasks.action）。
const (
	DomainActionRegister      = "register"
	DomainActionRenew         = "renew"
	DomainActionTransfer      = "transfer"
	DomainActionRedeem        = "redeem"
	DomainActionNameServers   = "nameservers"
	DomainActionChangeContact = "change_contact"
)

// 任务状态（domain_tasks.status）。
const (
	DomainTaskQueued    = "queued"    // 等提交
	DomainTaskRunning   = "running"   // 本进程正在执行（认领中）
	DomainTaskPolling   = "polling"   // 已提交，等上游结果
	DomainTaskSuccess   = "success"   // 成功
	DomainTaskFailed    = "failed"    // 失败
	DomainTaskSuspended = "suspended" // 挂起：上游余额不足 / 长时间无结果，等管理员处理
	DomainTaskCancelled = "cancelled" // 管理员取消（已退款）
)

// 模板在注册商的实名状态（domain_contact_registrars.status）。
const (
	ContactRegDraft    = "draft"    // 还没提交到该注册商（接口里没有这一行时也按 draft 返回）
	ContactRegPending  = "pending"  // 已提交，审核中
	ContactRegApproved = "approved" // 审核通过，可用于注册
	ContactRegRejected = "rejected" // 驳回
)

// DomainSuffix 后缀与价格。
type DomainSuffix struct {
	Id            int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	Suffix        string                 `db:"suffix" json:"suffix" orm:"suffix"`
	Registrar     string                 `db:"registrar" json:"registrar" orm:"registrar"`
	Enabled       bool                   `db:"enabled" json:"enabled" orm:"enabled"`
	IsTest        bool                   `db:"is_test" json:"is_test" orm:"is_test"`
	CostCurrency  string                 `db:"cost_currency" json:"cost_currency" orm:"cost_currency"`
	CostRegister  string                 `db:"cost_register" json:"cost_register" orm:"cost_register"`
	CostRenew     string                 `db:"cost_renew" json:"cost_renew" orm:"cost_renew"`
	CostTransfer  string                 `db:"cost_transfer" json:"cost_transfer" orm:"cost_transfer"`
	CostRedeem    string                 `db:"cost_redeem" json:"cost_redeem" orm:"cost_redeem"`
	MarkupType    string                 `db:"markup_type" json:"markup_type" orm:"markup_type"`
	MarkupValue   string                 `db:"markup_value" json:"markup_value" orm:"markup_value"`
	PriceRegister *string                `db:"price_register" json:"price_register" orm:"price_register"`
	PriceRenew    *string                `db:"price_renew" json:"price_renew" orm:"price_renew"`
	PriceTransfer *string                `db:"price_transfer" json:"price_transfer" orm:"price_transfer"`
	PriceRedeem   *string                `db:"price_redeem" json:"price_redeem" orm:"price_redeem"`
	PromoPrice    *string                `db:"promo_price" json:"promo_price" orm:"promo_price"`
	PromoStart    types.ZeroNullJsonTime `db:"promo_start" json:"promo_start" orm:"promo_start"`
	PromoEnd      types.ZeroNullJsonTime `db:"promo_end" json:"promo_end" orm:"promo_end"`
	MinYears      int                    `db:"min_years" json:"min_years" orm:"min_years"`
	MaxYears      int                    `db:"max_years" json:"max_years" orm:"max_years"`
	SortOrder     int                    `db:"sort_order" json:"sort_order" orm:"sort_order"`
	SyncedAt      types.ZeroNullJsonTime `db:"synced_at" json:"synced_at" orm:"synced_at"`
	CreatedAt     types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt     types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*DomainSuffix) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_suffixes", Schema: "public", Comment: "域名后缀与价格",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "suffix", Type: "varchar(64)", Comment: "后缀（带点小写，如 .com）", NotNull: true},
			{Name: "registrar", Type: "varchar(64)", Comment: "上游注册商插件标识", NotNull: true},
			{Name: "enabled", Type: "boolean", Comment: "是否在售", NotNull: true, Default: "false"},
			{Name: "is_test", Type: "boolean", Comment: "上游测试后缀", NotNull: true, Default: "false"},
			{Name: "cost_currency", Type: "varchar(8)", Comment: "上游报价币种（成本已折本位币）", NotNull: true, Default: "'CNY'"},
			{Name: "cost_register", Type: "numeric(12,2)", Comment: "成本-首年注册", NotNull: true, Default: "0"},
			{Name: "cost_renew", Type: "numeric(12,2)", Comment: "成本-续费/年", NotNull: true, Default: "0"},
			{Name: "cost_transfer", Type: "numeric(12,2)", Comment: "成本-转入", NotNull: true, Default: "0"},
			{Name: "cost_redeem", Type: "numeric(12,2)", Comment: "成本-赎回", NotNull: true, Default: "0"},
			{Name: "markup_type", Type: "varchar(16)", Comment: "加价方式：空=用默认规则 percent fixed", NotNull: true, Default: "''"},
			{Name: "markup_value", Type: "numeric(12,4)", Comment: "加价值", NotNull: true, Default: "0"},
			{Name: "price_register", Type: "numeric(12,2)", Comment: "手填首年价（空=按成本加价）"},
			{Name: "price_renew", Type: "numeric(12,2)", Comment: "手填续费价/年"},
			{Name: "price_transfer", Type: "numeric(12,2)", Comment: "手填转入价"},
			{Name: "price_redeem", Type: "numeric(12,2)", Comment: "手填赎回价"},
			{Name: "promo_price", Type: "numeric(12,2)", Comment: "特惠首年价"},
			{Name: "promo_start", Type: "timestamptz", Comment: "特惠开始"},
			{Name: "promo_end", Type: "timestamptz", Comment: "特惠结束"},
			{Name: "min_years", Type: "integer", Comment: "最少年限", NotNull: true, Default: "1"},
			{Name: "max_years", Type: "integer", Comment: "最多年限", NotNull: true, Default: "10"},
			{Name: "sort_order", Type: "integer", Comment: "排序（小在前）", NotNull: true, Default: "0"},
			{Name: "synced_at", Type: "timestamptz", Comment: "最近同步成本价"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_domain_suffixes_suffix", Columns: []string{"suffix"}, Unique: true, Method: "btree"},
		},
	}
}

// DomainContact 持有人信息模板。证件照不落库，证件号只存掩码。
type DomainContact struct {
	Id             int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId       int64                  `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	Alias          string                 `db:"alias" json:"alias" orm:"alias"`
	Type           string                 `db:"type" json:"type" orm:"type"`
	Owner          string                 `db:"owner" json:"owner" orm:"owner"`
	OwnerEn        string                 `db:"owner_en" json:"owner_en" orm:"owner_en"`
	Contact        string                 `db:"contact" json:"contact" orm:"contact"`
	ContactEn      string                 `db:"contact_en" json:"contact_en" orm:"contact_en"`
	Country        string                 `db:"country" json:"country" orm:"country"`
	Province       string                 `db:"province" json:"province" orm:"province"`
	City           string                 `db:"city" json:"city" orm:"city"`
	Address        string                 `db:"address" json:"address" orm:"address"`
	AddressEn      string                 `db:"address_en" json:"address_en" orm:"address_en"`
	Zip            string                 `db:"zip" json:"zip" orm:"zip"`
	Phone          string                 `db:"phone" json:"phone" orm:"phone"`
	Email          string                 `db:"email" json:"email" orm:"email"`
	IdType         string                 `db:"id_type" json:"id_type" orm:"id_type"`
	IdNumberMasked string                 `db:"id_number_masked" json:"id_number_masked" orm:"id_number_masked"`
	Locked         bool                   `db:"locked" json:"locked" orm:"locked"`
	CreatedAt      types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
	DeletedAt      types.ZeroNullJsonTime `db:"deleted_at" json:"-" orm:"deleted_at"`
}

func (*DomainContact) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_contacts", Schema: "public", Comment: "域名持有人信息模板",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "alias", Type: "varchar(64)", Comment: "备注名", NotNull: true, Default: "''"},
			{Name: "type", Type: "varchar(16)", Comment: "personal / enterprise", NotNull: true},
			{Name: "owner", Type: "varchar(128)", Comment: "持有人（个人姓名/企业名称）", NotNull: true},
			{Name: "owner_en", Type: "varchar(128)", Comment: "持有人英文/拼音", NotNull: true, Default: "''"},
			{Name: "contact", Type: "varchar(64)", Comment: "联系人", NotNull: true, Default: "''"},
			{Name: "contact_en", Type: "varchar(128)", Comment: "联系人英文", NotNull: true, Default: "''"},
			{Name: "country", Type: "varchar(8)", Comment: "国家（ISO 两位）", NotNull: true, Default: "'CN'"},
			{Name: "province", Type: "varchar(64)", Comment: "省", NotNull: true, Default: "''"},
			{Name: "city", Type: "varchar(64)", Comment: "市", NotNull: true, Default: "''"},
			{Name: "address", Type: "varchar(255)", Comment: "地址", NotNull: true, Default: "''"},
			{Name: "address_en", Type: "varchar(255)", Comment: "英文地址", NotNull: true, Default: "''"},
			{Name: "zip", Type: "varchar(16)", Comment: "邮编", NotNull: true, Default: "''"},
			{Name: "phone", Type: "varchar(32)", Comment: "电话", NotNull: true, Default: "''"},
			{Name: "email", Type: "varchar(128)", Comment: "邮箱", NotNull: true, Default: "''"},
			{Name: "id_type", Type: "varchar(32)", Comment: "证件类型", NotNull: true, Default: "''"},
			{Name: "id_number_masked", Type: "varchar(64)", Comment: "证件号掩码（原号码不落库）", NotNull: true, Default: "''"},
			{Name: "locked", Type: "boolean", Comment: "已提交过实名：持有人与证件不能再改", NotNull: true, Default: "false"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
			{Name: "deleted_at", Type: "timestamptz", Comment: "删除时间"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_domain_contacts_tenant", Columns: []string{"tenant_id"}, Method: "btree", Where: "deleted_at IS NULL"},
		},
	}
}

// DomainContactRegistrar 模板在某个注册商的上游编号与实名状态。
type DomainContactRegistrar struct {
	Id          int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	ContactId   int64                  `db:"contact_id" json:"contact_id" orm:"contact_id"`
	TenantId    int64                  `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	Registrar   string                 `db:"registrar" json:"registrar" orm:"registrar"`
	UpstreamId  string                 `db:"upstream_id" json:"upstream_id" orm:"upstream_id"`
	Status      string                 `db:"status" json:"status" orm:"status"`
	Reason      string                 `db:"reason" json:"reason" orm:"reason"`
	SubmittedAt types.ZeroNullJsonTime `db:"submitted_at" json:"submitted_at" orm:"submitted_at"`
	ReviewedAt  types.ZeroNullJsonTime `db:"reviewed_at" json:"reviewed_at" orm:"reviewed_at"`
	CheckedAt   types.ZeroNullJsonTime `db:"checked_at" json:"checked_at" orm:"checked_at"`
	CreatedAt   types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt   types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*DomainContactRegistrar) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_contact_registrars", Schema: "public", Comment: "持有人模板在各注册商的实名状态",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "contact_id", Type: "bigint", Comment: "模板", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "registrar", Type: "varchar(64)", Comment: "注册商插件", NotNull: true},
			{Name: "upstream_id", Type: "varchar(128)", Comment: "上游模板编号", NotNull: true, Default: "''"},
			{Name: "status", Type: "varchar(16)", Comment: "draft/pending/approved/rejected", NotNull: true, Default: "'draft'"},
			{Name: "reason", Type: "text", Comment: "驳回原因", NotNull: true, Default: "''"},
			{Name: "submitted_at", Type: "timestamptz", Comment: "提交时间"},
			{Name: "reviewed_at", Type: "timestamptz", Comment: "审核出结果时间"},
			{Name: "checked_at", Type: "timestamptz", Comment: "最近查询上游时间"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_domain_contact_registrars", Columns: []string{"contact_id", "registrar"}, Unique: true, Method: "btree"},
			{Name: "idx_domain_contact_registrars_status", Columns: []string{"status", "checked_at"}, Method: "btree"},
		},
	}
}

// Domain 客户的域名。
type Domain struct {
	Id             int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId       int64                  `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	Name           string                 `db:"name" json:"name" orm:"name"`
	UnicodeName    string                 `db:"unicode_name" json:"unicode_name" orm:"unicode_name"`
	Suffix         string                 `db:"suffix" json:"suffix" orm:"suffix"`
	Registrar      string                 `db:"registrar" json:"registrar" orm:"registrar"`
	ContactId      int64                  `db:"contact_id" json:"contact_id" orm:"contact_id"`
	Status         string                 `db:"status" json:"status" orm:"status"`
	Source         string                 `db:"source" json:"source" orm:"source"`
	RegisteredAt   types.ZeroNullJsonTime `db:"registered_at" json:"registered_at" orm:"registered_at"`
	ExpiresAt      types.ZeroNullJsonTime `db:"expires_at" json:"expires_at" orm:"expires_at"`
	AutoRenew      bool                   `db:"auto_renew" json:"auto_renew" orm:"auto_renew"`
	DnsMode        string                 `db:"dns_mode" json:"dns_mode" orm:"dns_mode"`
	NameServers    types.ANY              `db:"name_servers" json:"name_servers" orm:"name_servers"`
	Locked         bool                   `db:"locked" json:"locked" orm:"locked"`
	UpstreamStatus string                 `db:"upstream_status" json:"upstream_status" orm:"upstream_status"`
	RemindStage    int                    `db:"remind_stage" json:"-" orm:"remind_stage"`
	Live           bool                   `db:"live" json:"-" orm:"live"`
	LastSyncedAt   types.ZeroNullJsonTime `db:"last_synced_at" json:"last_synced_at" orm:"last_synced_at"`
	CreatedAt      types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*Domain) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_names", Schema: "public", Comment: "客户域名",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "name", Type: "varchar(255)", Comment: "域名（小写 ASCII/punycode）", NotNull: true},
			{Name: "unicode_name", Type: "varchar(255)", Comment: "域名原文（中文域名）", NotNull: true, Default: "''"},
			{Name: "suffix", Type: "varchar(64)", Comment: "后缀", NotNull: true},
			{Name: "registrar", Type: "varchar(64)", Comment: "注册商插件", NotNull: true},
			{Name: "contact_id", Type: "bigint", Comment: "持有人模板", NotNull: true, Default: "0"},
			{Name: "status", Type: "varchar(24)", Comment: "pending/transferring/active/expired/redemption/failed/deleted", NotNull: true},
			{Name: "source", Type: "varchar(16)", Comment: "register / transfer", NotNull: true, Default: "'register'"},
			{Name: "registered_at", Type: "timestamptz", Comment: "注册时间"},
			{Name: "expires_at", Type: "timestamptz", Comment: "到期时间"},
			{Name: "auto_renew", Type: "boolean", Comment: "到期前自动续费", NotNull: true, Default: "false"},
			{Name: "dns_mode", Type: "varchar(16)", Comment: "default=注册商默认 DNS custom=自定义", NotNull: true, Default: "'default'"},
			{Name: "name_servers", Type: "jsonb", Comment: "DNS 服务器", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "locked", Type: "boolean", Comment: "注册商锁", NotNull: true, Default: "false"},
			{Name: "upstream_status", Type: "varchar(64)", Comment: "上游原始状态", NotNull: true, Default: "''"},
			{Name: "remind_stage", Type: "integer", Comment: "本到期周期已发到期提醒的最近一档（天）", NotNull: true, Default: "0"},
			{Name: "live", Type: "boolean", Comment: "有效记录（状态不是 failed/deleted），唯一约束只管有效记录", NotNull: true, Default: "true"},
			{Name: "last_synced_at", Type: "timestamptz", Comment: "最近与上游同步"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 一个域名在平台上同时只能有一条有效记录（失败/已删除的不算）。
			// 部分索引的条件用布尔列 live 而不是 status NOT IN (...)：迁移器比较 WHERE 时
			// 认不出 pg 回读的 `(status)::text <> ALL (ARRAY[...])`，每次启动都会 DROP + CREATE 一遍。
			{Name: "uk_domain_names_live", Columns: []string{"name"}, Unique: true, Method: "btree", Where: "live"},
			{Name: "idx_domain_names_tenant", Columns: []string{"tenant_id", "status"}, Method: "btree"},
			{Name: "idx_domain_names_expires", Columns: []string{"expires_at"}, Method: "btree"},
		},
	}
}

// DomainOrderItem 订单里的一条域名行。
type DomainOrderItem struct {
	Id           int64          `db:"id" json:"id" orm:"id,auto,pk"`
	OrderId      int64          `db:"order_id" json:"order_id" orm:"order_id"`
	TenantId     int64          `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	DomainId     int64          `db:"domain_id" json:"domain_id" orm:"domain_id"`
	Name         string         `db:"name" json:"name" orm:"name"`
	UnicodeName  string         `db:"unicode_name" json:"unicode_name" orm:"unicode_name"`
	Suffix       string         `db:"suffix" json:"suffix" orm:"suffix"`
	Registrar    string         `db:"registrar" json:"registrar" orm:"registrar"`
	Action       string         `db:"action" json:"action" orm:"action"`
	Years        int            `db:"years" json:"years" orm:"years"`
	Amount       string         `db:"amount" json:"amount" orm:"amount"`
	Discount     string         `db:"discount" json:"discount" orm:"discount"`
	PaidAmount   string         `db:"paid_amount" json:"paid_amount" orm:"paid_amount"`
	Status       string         `db:"status" json:"status" orm:"status"`
	Settings     types.ANY      `db:"settings" json:"-" orm:"settings"`
	RefundAmount string         `db:"refund_amount" json:"refund_amount" orm:"refund_amount"`
	RefundNo     string         `db:"refund_no" json:"refund_no" orm:"refund_no"`
	FailReason   string         `db:"fail_reason" json:"fail_reason" orm:"fail_reason"`
	CreatedAt    types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt    types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*DomainOrderItem) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_order_items", Schema: "public", Comment: "订单里的域名行",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "order_id", Type: "bigint", Comment: "订单", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "domain_id", Type: "bigint", Comment: "域名（注册/转入在付款后才有）", NotNull: true, Default: "0"},
			{Name: "name", Type: "varchar(255)", Comment: "域名", NotNull: true},
			{Name: "unicode_name", Type: "varchar(255)", Comment: "域名原文", NotNull: true, Default: "''"},
			{Name: "suffix", Type: "varchar(64)", Comment: "后缀", NotNull: true},
			{Name: "registrar", Type: "varchar(64)", Comment: "注册商插件", NotNull: true},
			{Name: "action", Type: "varchar(24)", Comment: "register/renew/transfer/redeem", NotNull: true},
			{Name: "years", Type: "integer", Comment: "年限", NotNull: true, Default: "1"},
			{Name: "amount", Type: "numeric(12,2)", Comment: "金额（折前）", NotNull: true},
			{Name: "discount", Type: "numeric(12,2)", Comment: "分摊到本行的券抵扣", NotNull: true, Default: "0"},
			{Name: "paid_amount", Type: "numeric(12,2)", Comment: "本行实付（失败时按它退款）", NotNull: true},
			{Name: "status", Type: "varchar(16)", Comment: "unpaid/queued/processing/success/failed/refunded/suspended/cancelled", NotNull: true, Default: "'unpaid'"},
			{Name: "settings", Type: "jsonb", Comment: "结算时的域名设置（模板/DNS/自动续费/转移码）", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "refund_amount", Type: "numeric(12,2)", Comment: "已退金额", NotNull: true, Default: "0"},
			{Name: "refund_no", Type: "varchar(64)", Comment: "退款单号", NotNull: true, Default: "''"},
			{Name: "fail_reason", Type: "text", Comment: "失败原因", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_domain_order_items_order", Columns: []string{"order_id"}, Method: "btree"},
			{Name: "idx_domain_order_items_tenant", Columns: []string{"tenant_id", "created_at"}, Method: "btree"},
			{Name: "idx_domain_order_items_domain", Columns: []string{"domain_id"}, Method: "btree", Where: "domain_id > 0"},
		},
	}
}

// DomainTask 一次向上游提交的操作。
type DomainTask struct {
	Id             int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	TaskNo         string                 `db:"task_no" json:"task_no" orm:"task_no"`
	TenantId       int64                  `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	DomainId       int64                  `db:"domain_id" json:"domain_id" orm:"domain_id"`
	OrderItemId    int64                  `db:"order_item_id" json:"order_item_id" orm:"order_item_id"`
	OrderId        int64                  `db:"order_id" json:"order_id" orm:"order_id"`
	Registrar      string                 `db:"registrar" json:"registrar" orm:"registrar"`
	Action         string                 `db:"action" json:"action" orm:"action"`
	Name           string                 `db:"name" json:"name" orm:"name"`
	Status         string                 `db:"status" json:"status" orm:"status"`
	UpstreamTaskId string                 `db:"upstream_task_id" json:"upstream_task_id" orm:"upstream_task_id"`
	SubmitSeq      int                    `db:"submit_seq" json:"submit_seq" orm:"submit_seq"`
	Attempts       int                    `db:"attempts" json:"attempts" orm:"attempts"`
	NextRunAt      types.ZeroNullJsonTime `db:"next_run_at" json:"next_run_at" orm:"next_run_at"`
	Request        types.ANY              `db:"request" json:"-" orm:"request"`
	Result         types.ANY              `db:"result" json:"result" orm:"result"`
	FailCode       string                 `db:"fail_code" json:"fail_code" orm:"fail_code"`
	LastError      string                 `db:"last_error" json:"last_error" orm:"last_error"`
	ActorType      string                 `db:"actor_type" json:"actor_type" orm:"actor_type"`
	ActorId        int64                  `db:"actor_id" json:"actor_id" orm:"actor_id"`
	LockedAt       types.ZeroNullJsonTime `db:"locked_at" json:"-" orm:"locked_at"`
	SubmittedAt    types.ZeroNullJsonTime `db:"submitted_at" json:"submitted_at" orm:"submitted_at"`
	FinishedAt     types.ZeroNullJsonTime `db:"finished_at" json:"finished_at" orm:"finished_at"`
	CreatedAt      types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*DomainTask) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_tasks", Schema: "public", Comment: "域名上游任务",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "task_no", Type: "varchar(40)", Comment: "任务号（上游幂等键前缀）", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "domain_id", Type: "bigint", Comment: "域名", NotNull: true, Default: "0"},
			{Name: "order_item_id", Type: "bigint", Comment: "域名订单行（无关订单的操作为 0）", NotNull: true, Default: "0"},
			{Name: "order_id", Type: "bigint", Comment: "订单", NotNull: true, Default: "0"},
			{Name: "registrar", Type: "varchar(64)", Comment: "注册商插件", NotNull: true},
			{Name: "action", Type: "varchar(24)", Comment: "register/renew/transfer/redeem/nameservers/change_contact", NotNull: true},
			{Name: "name", Type: "varchar(255)", Comment: "域名", NotNull: true},
			{Name: "status", Type: "varchar(16)", Comment: "queued/running/polling/success/failed/suspended/cancelled", NotNull: true, Default: "'queued'"},
			{Name: "upstream_task_id", Type: "varchar(128)", Comment: "上游任务号", NotNull: true, Default: "''"},
			{Name: "submit_seq", Type: "integer", Comment: "第几次提交（重试换新幂等键）", NotNull: true, Default: "1"},
			{Name: "attempts", Type: "integer", Comment: "临时错误重试次数", NotNull: true, Default: "0"},
			{Name: "next_run_at", Type: "timestamptz", Comment: "下次执行时间"},
			{Name: "request", Type: "jsonb", Comment: "提交参数", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "result", Type: "jsonb", Comment: "上游结果", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "fail_code", Type: "varchar(32)", Comment: "失败分类", NotNull: true, Default: "''"},
			{Name: "last_error", Type: "text", Comment: "最近错误", NotNull: true, Default: "''"},
			{Name: "actor_type", Type: "varchar(16)", Comment: "system/user/admin", NotNull: true, Default: "'system'"},
			{Name: "actor_id", Type: "bigint", Comment: "操作人", NotNull: true, Default: "0"},
			{Name: "locked_at", Type: "timestamptz", Comment: "认领时间"},
			{Name: "submitted_at", Type: "timestamptz", Comment: "提交上游时间"},
			{Name: "finished_at", Type: "timestamptz", Comment: "结束时间"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_domain_tasks_no", Columns: []string{"task_no"}, Unique: true, Method: "btree"},
			// 一条订单行只对应一个任务：重复履约（MQ 重投 / 对账补偿）不会重复提交上游
			{Name: "uk_domain_tasks_item", Columns: []string{"order_item_id"}, Unique: true, Method: "btree", Where: "order_item_id > 0"},
			{Name: "idx_domain_tasks_due", Columns: []string{"status", "next_run_at"}, Method: "btree"},
			{Name: "idx_domain_tasks_domain", Columns: []string{"domain_id", "created_at"}, Method: "btree"},
			{Name: "idx_domain_tasks_tenant", Columns: []string{"tenant_id", "created_at"}, Method: "btree"},
		},
	}
}

// DomainSetting 域名业务设置（键值）。
type DomainSetting struct {
	Key       string         `db:"key" json:"key" orm:"key,pk"`
	Value     types.ANY      `db:"value" json:"value" orm:"value"`
	UpdatedBy int64          `db:"updated_by" json:"updated_by" orm:"updated_by"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*DomainSetting) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "domain_settings", Schema: "public", Comment: "域名业务设置",
		Columns: []migrate.ColumnMeta{
			{Name: "key", Type: "varchar(96)", Comment: "键", NotNull: true, IsPK: true},
			{Name: "value", Type: "jsonb", Comment: "值", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "updated_by", Type: "bigint", Comment: "最后修改的管理员", NotNull: true, Default: "0"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}

// DomainMigrationEntities 域名业务的全部迁移实体。
func DomainMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&DomainSuffix{}, &DomainContact{}, &DomainContactRegistrar{}, &Domain{},
		&DomainOrderItem{}, &DomainTask{}, &DomainSetting{},
	}
}
