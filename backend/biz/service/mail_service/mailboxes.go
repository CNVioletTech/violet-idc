package mail_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
)

// loadMailbox 取一个邮箱（tenantID=0 不限租户）。事务里用 loadMailboxIn。
func loadMailbox(ctx context.Context, tenantID, id int64) (*entity.MailMailbox, bool) {
	return loadMailboxIn(ctx, globals.DB.Pool, tenantID, id)
}

// loadMailboxIn 同 loadMailbox，用调用方手里的连接查。
func loadMailboxIn(ctx context.Context, db postgres.Querier, tenantID, id int64) (*entity.MailMailbox, bool) {
	if id <= 0 {
		return nil, false
	}
	q := `SELECT * FROM mail_mailboxes WHERE id = $1`
	args := []any{id}
	if tenantID > 0 {
		q += ` AND tenant_id = $2`
		args = append(args, tenantID)
	}
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, false
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailMailbox])
	if err != nil || len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

// liveStatus 能续费、能操作的状态。
func liveStatus(st string) bool {
	return st == entity.MailStatusActive || st == entity.MailStatusExpired
}

// MailboxView 邮箱（接口用）。
type MailboxView struct {
	entity.MailMailbox
	ProviderTitle string `json:"provider_title"`
	// DaysLeft 距到期天数（已过期为负）；未开通为 null
	DaysLeft *int `json:"days_left"`
	// Features 所在服务商支持的功能（前端据此显示 / 隐藏「升级版本」「换绑域名」）
	Features Features `json:"features"`
	// BusyActions 正在处理中 / 待支付的操作（对应按钮置灰）
	BusyActions []string `json:"busy_actions"`
	// Prices 当前版本的售价（版本停售或服务商停用时为空）
	Prices *Prices `json:"prices,omitempty"`
	// RenewPrice 续费 1 年的金额（当前用户数）
	RenewPrice string `json:"renew_price,omitempty"`
	// UpgradeTo 能升级到的版本
	UpgradeTo []EditionRef `json:"upgrade_to"`
	// MinUsers / MaxUsers 用户数范围（加用户时的上限）
	MinUsers   int    `json:"min_users"`
	MaxUsers   int    `json:"max_users"`
	TenantName string `json:"tenant_name,omitempty"`
}

// busyActions 一批邮箱各自正在处理中 / 待支付的操作（一次查完，列表不逐行查库）。
func busyActions(ctx context.Context, ids []int64) map[int64][]string {
	out := map[int64][]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT mailbox_id, action FROM mail_tasks WHERE mailbox_id = ANY($1)
		AND status IN ('queued','running','polling','suspended')
		UNION SELECT i.mailbox_id, i.action FROM mail_order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.mailbox_id = ANY($1) AND i.status = 'unpaid' AND (o.status = 1 OR `+openOrderSQL("o")+`)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var a string
		if rows.Scan(&id, &a) == nil {
			out[id] = append(out[id], a)
		}
	}
	return out
}

func mailboxViews(ctx context.Context, list []entity.MailMailbox, withTenant bool) []MailboxView {
	out := make([]MailboxView, 0, len(list))
	s := LoadSettings(ctx)
	now := nowFn()
	ids := make([]int64, 0, len(list))
	tids := make([]int64, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.Id)
		tids = append(tids, m.TenantId)
	}
	busy := busyActions(ctx, ids)
	var names map[int64]string
	if withTenant {
		names = tenantNames(ctx, tids)
	}
	for _, m := range list {
		v := MailboxView{MailMailbox: m, ProviderTitle: providerTitle(m.Provider), BusyActions: busy[m.Id], UpgradeTo: []EditionRef{}}
		if v.BusyActions == nil {
			v.BusyActions = []string{}
		}
		if m.UnicodeDomain == "" {
			v.UnicodeDomain = m.Domain
		}
		if exp := time.Time(m.ExpiresAt); !exp.IsZero() {
			d := remainingDays(exp, now)
			if !exp.After(now) {
				d = -int(now.Sub(exp).Hours() / 24)
			}
			v.DaysLeft = &d
		}
		p, pok := providerForExisting(ctx, m.Provider)
		if pok {
			v.Features = featuresOf(ctx, p)
		}
		if row, ok := editionByID(ctx, m.EditionId); ok {
			v.MinUsers, v.MaxUsers, _, _ = limits(row, p, s)
			if pok {
				pr := priced(row, s)
				if money.IsPositive(pr.Renew) {
					v.Prices = &pr
					v.RenewPrice = RenewAmount(pr, m.Users, 1)
				}
				v.UpgradeTo = upgradeTargets(ctx, row, p, s)
			}
		}
		if withTenant {
			v.TenantName = names[m.TenantId]
		}
		out = append(out, v)
	}
	return out
}

// MailboxFilter 邮箱列表筛选。
type MailboxFilter struct {
	TenantID     int64
	Keyword      string
	Status       string // 见 entity.MailStatus*；expiring = 30 天内到期
	Provider     string
	ExpiringDays int
	AutoRenew    *bool
	// Admin 管理端查询（带租户名；TenantID 此时只是筛选条件）
	Admin bool
	Page  int
	Limit int
}

// ListMailboxes 邮箱列表（tenantID=0 管理端）。默认不含开通失败的。
func ListMailboxes(ctx context.Context, f MailboxFilter) ([]MailboxView, int64) {
	page, limit := clampPage(f.Page, f.Limit)
	where := []string{"1=1"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + itoa(len(args)) }
	if f.TenantID > 0 {
		where = append(where, "tenant_id = "+arg(f.TenantID))
	}
	switch f.Status {
	case "":
		where = append(where, "status <> 'failed'")
	case "expiring":
		where = append(where, "status = 'active' AND expires_at <= NOW() + INTERVAL '30 days'")
	default:
		where = append(where, "status = "+arg(f.Status))
	}
	if f.ExpiringDays > 0 {
		where = append(where, "expires_at IS NOT NULL AND expires_at <= NOW() + make_interval(days => "+arg(f.ExpiringDays)+")")
	}
	if f.Provider != "" {
		where = append(where, "provider = "+arg(f.Provider))
	}
	if f.AutoRenew != nil {
		where = append(where, "auto_renew = "+arg(*f.AutoRenew))
	}
	if kw := strings.ToLower(strings.TrimSpace(f.Keyword)); kw != "" {
		p := arg("%" + kw + "%")
		where = append(where, "(domain ILIKE "+p+" OR unicode_domain ILIKE "+p+" OR edition_title ILIKE "+p+")")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_mailboxes WHERE `+cond, args...).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM mail_mailboxes WHERE `+cond+
		` ORDER BY (status = 'pending_domain') DESC, expires_at NULLS FIRST, id DESC LIMIT `+itoa(limit)+` OFFSET `+itoa((page-1)*limit), args...)
	if err != nil {
		return []MailboxView{}, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailMailbox])
	if err != nil {
		return []MailboxView{}, total
	}
	return mailboxViews(ctx, list, f.Admin || f.TenantID == 0), total
}

// GetMailbox 邮箱详情（tenantID=0 管理端）。
func GetMailbox(ctx context.Context, tenantID, id int64) (*MailboxView, *Err) {
	m, ok := loadMailbox(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.MailNotFound)
	}
	v := mailboxViews(ctx, []entity.MailMailbox{*m}, tenantID == 0)[0]
	return &v, nil
}

// Overview 客户端总览数字。
type Overview struct {
	Total         int `json:"total"`
	Active        int `json:"active"`
	PendingDomain int `json:"pending_domain"`
	Opening       int `json:"opening"`
	Expiring30    int `json:"expiring_30"`
	Expired       int `json:"expired"`
	AutoRenew     int `json:"auto_renew"`
	Users         int `json:"users"` // 全部有效邮箱的用户数之和
	TasksActive   int `json:"tasks_active"`
}

// GetOverview 总览。
func GetOverview(ctx context.Context, tenantID int64) Overview {
	var o Overview
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE status NOT IN ('failed','closed')),
		COUNT(*) FILTER (WHERE status = 'active'),
		COUNT(*) FILTER (WHERE status = 'pending_domain'),
		COUNT(*) FILTER (WHERE status = 'opening'),
		COUNT(*) FILTER (WHERE status = 'active' AND expires_at <= NOW() + INTERVAL '30 days'),
		COUNT(*) FILTER (WHERE status = 'expired'),
		COUNT(*) FILTER (WHERE auto_renew AND status IN ('active','expired')),
		COALESCE(SUM(users) FILTER (WHERE status IN ('active','expired','opening','pending_domain')), 0)
		FROM mail_mailboxes WHERE tenant_id = $1`, tenantID).
		Scan(&o.Total, &o.Active, &o.PendingDomain, &o.Opening, &o.Expiring30, &o.Expired, &o.AutoRenew, &o.Users)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_tasks WHERE tenant_id = $1 AND status IN ('queued','running','polling','suspended')`,
		tenantID).Scan(&o.TasksActive)
	return o
}

// countMailboxes 产品线上显示的邮箱数：开通失败和已关闭的不算。tenantID = 0 算全平台。
func countMailboxes(ctx context.Context, tenantID int64) int64 {
	if !dbReady() {
		return 0
	}
	q := `SELECT COUNT(*) FROM mail_mailboxes WHERE status NOT IN ('failed','closed')`
	args := []any{}
	if tenantID > 0 {
		q += ` AND tenant_id = $1`
		args = append(args, tenantID)
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}

// BatchResult 批量操作里一个邮箱的结果。
type BatchResult struct {
	Id      int64  `json:"id"`
	Domain  string `json:"domain"`
	OK      bool   `json:"ok"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// SetAutoRenew 批量开关自动续费。
func SetAutoRenew(ctx context.Context, tenantID int64, ids []int64, enabled bool) ([]BatchResult, *Err) {
	ids = dedupIDs(ids)
	if len(ids) == 0 || len(ids) > 200 {
		return nil, failf(code.MailInvalidRequest, "一次 1–200 个")
	}
	out := []BatchResult{}
	for _, id := range ids {
		m, ok := loadMailbox(ctx, tenantID, id)
		if !ok {
			out = append(out, BatchResult{Id: id, Code: code.MailNotFound, Message: "邮箱不存在"})
			continue
		}
		if m.Status == entity.MailStatusFailed || m.Status == entity.MailStatusClosed {
			out = append(out, BatchResult{Id: id, Domain: m.Domain, Code: code.MailStatusInvalid, Message: "邮箱已失效"})
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET auto_renew = $2, updated_at = NOW() WHERE id = $1`, id, enabled); err != nil {
			out = append(out, BatchResult{Id: id, Domain: m.Domain, Code: code.MailSaveFailed, Message: err.Error()})
			continue
		}
		out = append(out, BatchResult{Id: id, Domain: m.Domain, OK: true})
	}
	return out, nil
}

// mailboxesWhere 按条件取邮箱整行（cond 是代码里写死的 SQL 片段，可带 $n 参数）。
func mailboxesWhere(ctx context.Context, cond string, args ...any) ([]entity.MailMailbox, error) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM mail_mailboxes WHERE `+cond, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailMailbox])
}
