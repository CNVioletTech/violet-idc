// 手写实体（无 proto 源）：企业邮箱业务。
//
// 与域名一样是核心原生业务，有自己的表；订单、支付、余额、优惠券、站内信复用现有的。
//
//	mail_editions      服务商声明的版本与价格（每个服务商的每个版本一行：成本、加价、手填价、上下架）
//	mail_mailboxes     客户的企业邮箱（一次购买一个；可以先买后绑定域名）
//	mail_order_items   订单里的邮箱行（开通 / 续费 / 加用户 / 升级版本）
//	mail_tasks         向上游提交的每一次操作（开通、续费、加用户、升级、换绑域名），异步轮询
//	mail_settings      业务设置（默认加价、最少用户数、自动续费、提醒档位…）
//
// 整个文件属于商业版功能，社区版用 build tag 剔除（见 internal/app/mail_module.go）。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 邮箱状态（mail_mailboxes.status）。
const (
	MailStatusPendingDomain = "pending_domain" // 已付款，待绑定域名（还没向上游开通）
	MailStatusOpening       = "opening"        // 开通中
	MailStatusActive        = "active"         // 正常
	MailStatusExpired       = "expired"        // 已过期（宽限期内可续费）
	MailStatusFailed        = "failed"         // 开通失败（已退款）
	MailStatusClosed        = "closed"         // 已关闭（过期太久 / 管理员关闭）
)

// 邮箱订单行状态（mail_order_items.status）。
const (
	MailItemUnpaid         = "unpaid"          // 订单未付款
	MailItemAwaitingDomain = "awaiting_domain" // 已付款，等客户绑定域名后开通
	MailItemQueued         = "queued"          // 等提交上游
	MailItemProcessing     = "processing"      // 已提交上游，处理中
	MailItemSuccess        = "success"
	MailItemFailed         = "failed"    // 失败（退款未能自动完成时停在这里）
	MailItemRefunded       = "refunded"  // 失败且已退回余额
	MailItemSuspended      = "suspended" // 上游余额不足 / 长时间无结果，等管理员
	MailItemCancelled      = "cancelled" // 订单取消
)

// 邮箱动作（mail_order_items.action / mail_tasks.action）。
const (
	MailActionCreate       = "create"
	MailActionRenew        = "renew"
	MailActionAddUsers     = "add_users"
	MailActionUpgrade      = "upgrade"
	MailActionChangeDomain = "change_domain"
)

// 任务状态（mail_tasks.status），与域名任务同一套。
const (
	MailTaskQueued    = "queued"
	MailTaskRunning   = "running"
	MailTaskPolling   = "polling"
	MailTaskSuccess   = "success"
	MailTaskFailed    = "failed"
	MailTaskSuspended = "suspended"
	MailTaskCancelled = "cancelled"
)

// MailEdition 服务商的一个版本与价格。
type MailEdition struct {
	Id             int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	Provider       string                 `db:"provider" json:"provider" orm:"provider"`
	Edition        string                 `db:"edition" json:"edition" orm:"edition"`
	Title          string                 `db:"title" json:"title" orm:"title"`
	Description    string                 `db:"description" json:"description" orm:"description"`
	Enabled        bool                   `db:"enabled" json:"enabled" orm:"enabled"`
	CostCurrency   string                 `db:"cost_currency" json:"cost_currency" orm:"cost_currency"`
	CostFirstYear  string                 `db:"cost_first_year" json:"cost_first_year" orm:"cost_first_year"`
	CostRenew      string                 `db:"cost_renew" json:"cost_renew" orm:"cost_renew"`
	CostPerUser    string                 `db:"cost_per_user" json:"cost_per_user" orm:"cost_per_user"`
	MarkupType     string                 `db:"markup_type" json:"markup_type" orm:"markup_type"`
	MarkupValue    string                 `db:"markup_value" json:"markup_value" orm:"markup_value"`
	PriceFirstYear *string                `db:"price_first_year" json:"price_first_year" orm:"price_first_year"`
	PriceRenew     *string                `db:"price_renew" json:"price_renew" orm:"price_renew"`
	PricePerUser   *string                `db:"price_per_user" json:"price_per_user" orm:"price_per_user"`
	MinUsers       int                    `db:"min_users" json:"min_users" orm:"min_users"`
	MaxUsers       int                    `db:"max_users" json:"max_users" orm:"max_users"`
	SortOrder      int                    `db:"sort_order" json:"sort_order" orm:"sort_order"`
	SyncedAt       types.ZeroNullJsonTime `db:"synced_at" json:"synced_at" orm:"synced_at"`
	CreatedAt      types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*MailEdition) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "mail_editions", Schema: "public", Comment: "企业邮箱版本与价格",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "provider", Type: "varchar(64)", Comment: "邮箱服务商插件", NotNull: true},
			{Name: "edition", Type: "varchar(64)", Comment: "版本标识（插件声明）", NotNull: true},
			{Name: "title", Type: "varchar(64)", Comment: "展示名（空=用插件的）", NotNull: true, Default: "''"},
			{Name: "description", Type: "varchar(500)", Comment: "说明（空=用插件的）", NotNull: true, Default: "''"},
			{Name: "enabled", Type: "boolean", Comment: "是否在售", NotNull: true, Default: "false"},
			{Name: "cost_currency", Type: "varchar(8)", Comment: "上游报价币种（成本已折本位币）", NotNull: true, Default: "'CNY'"},
			{Name: "cost_first_year", Type: "numeric(12,2)", Comment: "成本-首年 每用户每年", NotNull: true, Default: "0"},
			{Name: "cost_renew", Type: "numeric(12,2)", Comment: "成本-续费 每用户每年", NotNull: true, Default: "0"},
			{Name: "cost_per_user", Type: "numeric(12,2)", Comment: "成本-加用户/升级折算单价 每用户每年", NotNull: true, Default: "0"},
			{Name: "markup_type", Type: "varchar(16)", Comment: "加价方式：空=用默认规则 percent fixed", NotNull: true, Default: "''"},
			{Name: "markup_value", Type: "numeric(12,4)", Comment: "加价值", NotNull: true, Default: "0"},
			{Name: "price_first_year", Type: "numeric(12,2)", Comment: "手填首年价（空=按成本加价）"},
			{Name: "price_renew", Type: "numeric(12,2)", Comment: "手填续费价"},
			{Name: "price_per_user", Type: "numeric(12,2)", Comment: "手填每用户单价"},
			{Name: "min_users", Type: "integer", Comment: "最少用户数（0=按插件与默认设置）", NotNull: true, Default: "0"},
			{Name: "max_users", Type: "integer", Comment: "最多用户数（0=按插件与默认设置）", NotNull: true, Default: "0"},
			{Name: "sort_order", Type: "integer", Comment: "排序（小在前）", NotNull: true, Default: "0"},
			{Name: "synced_at", Type: "timestamptz", Comment: "最近同步成本价"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_mail_editions_provider_edition", Columns: []string{"provider", "edition"}, Unique: true, Method: "btree"},
		},
	}
}

// MailMailbox 客户的企业邮箱。
type MailMailbox struct {
	Id             int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId       int64                  `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	Provider       string                 `db:"provider" json:"provider" orm:"provider"`
	EditionId      int64                  `db:"edition_id" json:"edition_id" orm:"edition_id"`
	Edition        string                 `db:"edition" json:"edition" orm:"edition"`
	EditionTitle   string                 `db:"edition_title" json:"edition_title" orm:"edition_title"`
	Domain         string                 `db:"domain" json:"domain" orm:"domain"`
	UnicodeDomain  string                 `db:"unicode_domain" json:"unicode_domain" orm:"unicode_domain"`
	Users          int                    `db:"users" json:"users" orm:"users"`
	Years          int                    `db:"years" json:"years" orm:"years"`
	Status         string                 `db:"status" json:"status" orm:"status"`
	UpstreamId     string                 `db:"upstream_id" json:"upstream_id" orm:"upstream_id"`
	UpstreamStatus string                 `db:"upstream_status" json:"upstream_status" orm:"upstream_status"`
	OpenedAt       types.ZeroNullJsonTime `db:"opened_at" json:"opened_at" orm:"opened_at"`
	ExpiresAt      types.ZeroNullJsonTime `db:"expires_at" json:"expires_at" orm:"expires_at"`
	AutoRenew      bool                   `db:"auto_renew" json:"auto_renew" orm:"auto_renew"`
	WebmailUrl     string                 `db:"webmail_url" json:"webmail_url" orm:"webmail_url"`
	AdminAccount   string                 `db:"admin_account" json:"admin_account" orm:"admin_account"`
	PasswordSet    bool                   `db:"password_set" json:"password_set" orm:"password_set"`
	FailReason     string                 `db:"fail_reason" json:"fail_reason" orm:"fail_reason"`
	RemindStage    int                    `db:"remind_stage" json:"-" orm:"remind_stage"`
	Live           bool                   `db:"live" json:"-" orm:"live"`
	LastSyncedAt   types.ZeroNullJsonTime `db:"last_synced_at" json:"last_synced_at" orm:"last_synced_at"`
	CreatedAt      types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*MailMailbox) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "mail_mailboxes", Schema: "public", Comment: "客户的企业邮箱",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "provider", Type: "varchar(64)", Comment: "邮箱服务商插件", NotNull: true},
			{Name: "edition_id", Type: "bigint", Comment: "版本（mail_editions.id）", NotNull: true, Default: "0"},
			{Name: "edition", Type: "varchar(64)", Comment: "版本标识", NotNull: true},
			{Name: "edition_title", Type: "varchar(64)", Comment: "版本名（快照）", NotNull: true, Default: "''"},
			{Name: "domain", Type: "varchar(255)", Comment: "邮箱域名（小写 ASCII；空=待绑定）", NotNull: true, Default: "''"},
			{Name: "unicode_domain", Type: "varchar(255)", Comment: "域名原文（中文域名）", NotNull: true, Default: "''"},
			{Name: "users", Type: "integer", Comment: "用户数", NotNull: true},
			{Name: "years", Type: "integer", Comment: "购买年限（开通时用）", NotNull: true, Default: "1"},
			{Name: "status", Type: "varchar(24)", Comment: "pending_domain/opening/active/expired/failed/closed", NotNull: true},
			{Name: "upstream_id", Type: "varchar(128)", Comment: "上游编号", NotNull: true, Default: "''"},
			{Name: "upstream_status", Type: "varchar(64)", Comment: "上游原始状态", NotNull: true, Default: "''"},
			{Name: "opened_at", Type: "timestamptz", Comment: "开通时间"},
			{Name: "expires_at", Type: "timestamptz", Comment: "到期时间"},
			{Name: "auto_renew", Type: "boolean", Comment: "到期前自动续费", NotNull: true, Default: "false"},
			{Name: "webmail_url", Type: "varchar(512)", Comment: "webmail 登录地址（服务商给的）", NotNull: true, Default: "''"},
			{Name: "admin_account", Type: "varchar(255)", Comment: "管理员账号", NotNull: true, Default: "''"},
			{Name: "password_set", Type: "boolean", Comment: "客户已设置过管理员密码（平台不存密码）", NotNull: true, Default: "false"},
			{Name: "fail_reason", Type: "text", Comment: "最近一次开通失败 / 退回待绑定的原因", NotNull: true, Default: "''"},
			{Name: "remind_stage", Type: "integer", Comment: "本到期周期已发到期提醒的最近一档（天）", NotNull: true, Default: "0"},
			{Name: "live", Type: "boolean", Comment: "已绑定域名的有效邮箱（唯一约束只管有效记录）", NotNull: true, Default: "false"},
			{Name: "last_synced_at", Type: "timestamptz", Comment: "最近与上游同步"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 一个域名在平台上同时只能有一个有效邮箱（与 domain_names 同样用布尔列 live 做部分索引条件）
			{Name: "uk_mail_mailboxes_domain_live", Columns: []string{"domain"}, Unique: true, Method: "btree", Where: "live"},
			{Name: "idx_mail_mailboxes_tenant", Columns: []string{"tenant_id", "status"}, Method: "btree"},
			{Name: "idx_mail_mailboxes_expires", Columns: []string{"expires_at"}, Method: "btree"},
		},
	}
}

// MailOrderItem 订单里的一条邮箱行。
type MailOrderItem struct {
	Id              int64          `db:"id" json:"id" orm:"id,auto,pk"`
	OrderId         int64          `db:"order_id" json:"order_id" orm:"order_id"`
	TenantId        int64          `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	MailboxId       int64          `db:"mailbox_id" json:"mailbox_id" orm:"mailbox_id"`
	Provider        string         `db:"provider" json:"provider" orm:"provider"`
	EditionId       int64          `db:"edition_id" json:"edition_id" orm:"edition_id"`
	Edition         string         `db:"edition" json:"edition" orm:"edition"`
	EditionTitle    string         `db:"edition_title" json:"edition_title" orm:"edition_title"`
	TargetEditionId int64          `db:"target_edition_id" json:"target_edition_id" orm:"target_edition_id"`
	Action          string         `db:"action" json:"action" orm:"action"`
	Domain          string         `db:"domain" json:"domain" orm:"domain"`
	Users           int            `db:"users" json:"users" orm:"users"`
	AddUsers        int            `db:"add_users" json:"add_users" orm:"add_users"`
	Years           int            `db:"years" json:"years" orm:"years"`
	Days            int            `db:"days" json:"days" orm:"days"`
	Amount          string         `db:"amount" json:"amount" orm:"amount"`
	Discount        string         `db:"discount" json:"discount" orm:"discount"`
	PaidAmount      string         `db:"paid_amount" json:"paid_amount" orm:"paid_amount"`
	Status          string         `db:"status" json:"status" orm:"status"`
	Settings        types.ANY      `db:"settings" json:"-" orm:"settings"`
	RefundAmount    string         `db:"refund_amount" json:"refund_amount" orm:"refund_amount"`
	RefundNo        string         `db:"refund_no" json:"refund_no" orm:"refund_no"`
	FailReason      string         `db:"fail_reason" json:"fail_reason" orm:"fail_reason"`
	CreatedAt       types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt       types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*MailOrderItem) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "mail_order_items", Schema: "public", Comment: "订单里的企业邮箱行",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "order_id", Type: "bigint", Comment: "订单", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "mailbox_id", Type: "bigint", Comment: "邮箱（开通在付款后才有）", NotNull: true, Default: "0"},
			{Name: "provider", Type: "varchar(64)", Comment: "邮箱服务商插件", NotNull: true},
			{Name: "edition_id", Type: "bigint", Comment: "版本", NotNull: true, Default: "0"},
			{Name: "edition", Type: "varchar(64)", Comment: "版本标识", NotNull: true},
			{Name: "edition_title", Type: "varchar(64)", Comment: "版本名（快照）", NotNull: true, Default: "''"},
			{Name: "target_edition_id", Type: "bigint", Comment: "升级到的版本", NotNull: true, Default: "0"},
			{Name: "action", Type: "varchar(24)", Comment: "create/renew/add_users/upgrade", NotNull: true},
			{Name: "domain", Type: "varchar(255)", Comment: "邮箱域名（快照；开通时可为空=先买后绑定）", NotNull: true, Default: "''"},
			{Name: "users", Type: "integer", Comment: "用户数（开通/续费/升级时的总数）", NotNull: true, Default: "0"},
			{Name: "add_users", Type: "integer", Comment: "增加的用户数", NotNull: true, Default: "0"},
			{Name: "years", Type: "integer", Comment: "年限（开通/续费）", NotNull: true, Default: "0"},
			{Name: "days", Type: "integer", Comment: "按剩余时间折算的天数（加用户/升级）", NotNull: true, Default: "0"},
			{Name: "amount", Type: "numeric(12,2)", Comment: "金额（折前）", NotNull: true},
			{Name: "discount", Type: "numeric(12,2)", Comment: "分摊到本行的券抵扣", NotNull: true, Default: "0"},
			{Name: "paid_amount", Type: "numeric(12,2)", Comment: "本行实付（失败时按它退款）", NotNull: true},
			{Name: "status", Type: "varchar(24)", Comment: "unpaid/awaiting_domain/queued/processing/success/failed/refunded/suspended/cancelled", NotNull: true, Default: "'unpaid'"},
			{Name: "settings", Type: "jsonb", Comment: "结算时的设置（自动续费等）", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "refund_amount", Type: "numeric(12,2)", Comment: "已退金额", NotNull: true, Default: "0"},
			{Name: "refund_no", Type: "varchar(64)", Comment: "退款单号", NotNull: true, Default: "''"},
			{Name: "fail_reason", Type: "text", Comment: "失败原因", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_mail_order_items_order", Columns: []string{"order_id"}, Method: "btree"},
			{Name: "idx_mail_order_items_tenant", Columns: []string{"tenant_id", "created_at"}, Method: "btree"},
			{Name: "idx_mail_order_items_mailbox", Columns: []string{"mailbox_id"}, Method: "btree", Where: "mailbox_id > 0"},
		},
	}
}

// MailTask 一次向上游提交的操作。
type MailTask struct {
	Id             int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	TaskNo         string                 `db:"task_no" json:"task_no" orm:"task_no"`
	TenantId       int64                  `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	MailboxId      int64                  `db:"mailbox_id" json:"mailbox_id" orm:"mailbox_id"`
	OrderItemId    int64                  `db:"order_item_id" json:"order_item_id" orm:"order_item_id"`
	OrderId        int64                  `db:"order_id" json:"order_id" orm:"order_id"`
	Provider       string                 `db:"provider" json:"provider" orm:"provider"`
	Action         string                 `db:"action" json:"action" orm:"action"`
	Domain         string                 `db:"domain" json:"domain" orm:"domain"`
	Status         string                 `db:"status" json:"status" orm:"status"`
	UpstreamTaskId string                 `db:"upstream_task_id" json:"upstream_task_id" orm:"upstream_task_id"`
	SubmitSeq      int                    `db:"submit_seq" json:"submit_seq" orm:"submit_seq"`
	Attempts       int                    `db:"attempts" json:"attempts" orm:"attempts"`
	NextRunAt      types.ZeroNullJsonTime `db:"next_run_at" json:"next_run_at" orm:"next_run_at"`
	Request        types.ANY              `db:"request" json:"request" orm:"request"`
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

func (*MailTask) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "mail_tasks", Schema: "public", Comment: "企业邮箱上游任务",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", IsPK: true, IsAuto: true},
			{Name: "task_no", Type: "varchar(40)", Comment: "任务号（上游幂等键前缀）", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户", NotNull: true},
			{Name: "mailbox_id", Type: "bigint", Comment: "邮箱", NotNull: true, Default: "0"},
			{Name: "order_item_id", Type: "bigint", Comment: "邮箱订单行（换绑域名等无关订单的为 0）", NotNull: true, Default: "0"},
			{Name: "order_id", Type: "bigint", Comment: "订单", NotNull: true, Default: "0"},
			{Name: "provider", Type: "varchar(64)", Comment: "邮箱服务商插件", NotNull: true},
			{Name: "action", Type: "varchar(24)", Comment: "create/renew/add_users/upgrade/change_domain", NotNull: true},
			{Name: "domain", Type: "varchar(255)", Comment: "邮箱域名", NotNull: true, Default: "''"},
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
			{Name: "uk_mail_tasks_no", Columns: []string{"task_no"}, Unique: true, Method: "btree"},
			// 一条订单行只对应一个任务：重复履约不会重复提交上游；换域名重新开通时复用这条任务（submit_seq + 1）
			{Name: "uk_mail_tasks_item", Columns: []string{"order_item_id"}, Unique: true, Method: "btree", Where: "order_item_id > 0"},
			{Name: "idx_mail_tasks_due", Columns: []string{"status", "next_run_at"}, Method: "btree"},
			{Name: "idx_mail_tasks_mailbox", Columns: []string{"mailbox_id", "created_at"}, Method: "btree"},
			{Name: "idx_mail_tasks_tenant", Columns: []string{"tenant_id", "created_at"}, Method: "btree"},
		},
	}
}

// MailSetting 企业邮箱业务设置（键值）。
type MailSetting struct {
	Key       string         `db:"key" json:"key" orm:"key,pk"`
	Value     types.ANY      `db:"value" json:"value" orm:"value"`
	UpdatedBy int64          `db:"updated_by" json:"updated_by" orm:"updated_by"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*MailSetting) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "mail_settings", Schema: "public", Comment: "企业邮箱业务设置",
		Columns: []migrate.ColumnMeta{
			{Name: "key", Type: "varchar(96)", Comment: "键", NotNull: true, IsPK: true},
			{Name: "value", Type: "jsonb", Comment: "值", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "updated_by", Type: "bigint", Comment: "最后修改的管理员", NotNull: true, Default: "0"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}

// MailMigrationEntities 企业邮箱业务的全部迁移实体。
func MailMigrationEntities() []migrate.Entity {
	return []migrate.Entity{&MailEdition{}, &MailMailbox{}, &MailOrderItem{}, &MailTask{}, &MailSetting{}}
}
