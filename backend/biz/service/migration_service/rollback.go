package migration_service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 撤回一批迁移。
//
// 两条规矩：
//
//  1. 迁移之后只要有了新的业务数据（充值、订单、续费、工单……），整批拒绝并把新数据列出来。
//     撤回删的是客户、资金账户、机器这些「根」，根一删，后来挂上去的东西也跟着没了。
//  2. 检查、反向调账、删除、改任务状态都在同一个事务里，任何一步失败整体回滚，不留半截。
//
// 「新」按身份判断：迁移写进来的每一行在 migration_links 里都有登记，挂在这批客户、机器、
// 商品下面又没有登记的就是后来的。不靠时间也不靠标记，以前迁的老任务一样能判。

// 不能撤回的原因
const (
	RollbackReasonBusy           = "busy"              // 任务正在执行
	RollbackReasonOtherRunning   = "other_job_running" // 同一来源系统的另一个任务正在导入
	RollbackReasonRolledBack     = "rolled_back"       // 已经撤回过
	RollbackReasonNothingWritten = "nothing_written"   // 这个任务没有写进过数据
	RollbackReasonNewData        = "new_data"          // 迁移之后有了新的业务数据，见 blockers
	RollbackReasonCheckFailed    = "check_failed"      // 查库出错，暂时判断不了
)

// RollbackCheck 一条任务现在能不能撤回、为什么（详情接口的 data.rollback）。
type RollbackCheck struct {
	Allowed    bool              `json:"allowed"`
	ReasonCode string            `json:"reason_code"` // 能撤回时为空
	Reason     string            `json:"reason"`
	Blockers   []RollbackBlocker `json:"blockers"`
}

// RollbackBlocker 一类挡住撤回的新数据。
type RollbackBlocker struct {
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Count   int      `json:"count"`
	Samples []string `json:"samples"` // 最多 rollbackSampleSize 条，给人对照着去查
}

// RollbackResult 撤回结果：各类对象删了多少、保留了多少。
type RollbackResult struct {
	Deleted map[string]int `json:"deleted"`
	// Kept 迁移建的分组、分类、接入点这类公共配置，后来又被别的数据用上的，留着不删
	Kept map[string]int `json:"kept"`
}

// RollbackBlockedError 不允许撤回；Check 里是原因和挡住撤回的数据。
type RollbackBlockedError struct{ Check *RollbackCheck }

func (e *RollbackBlockedError) Error() string { return e.Check.Reason }

const rollbackSampleSize = 5

// rowQuerier 连接池和事务都满足：详情页用连接池查，真正撤回时在事务里再查一遍。
type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// created 本任务新建的某类对象的 id（SQL 子查询，$1 = 任务 id）。
func created(table string) string {
	return `(SELECT target_id FROM migration_links WHERE job_id = $1 AND kind = 'created' AND target_table = '` + table + `')`
}

// notMigrated 这一行没有任何迁移登记，也就是本平台后来自己产生的。
func notMigrated(table, idExpr string) string {
	return `NOT EXISTS (SELECT 1 FROM migration_links nl WHERE nl.target_table = '` + table + `' AND nl.target_id = ` + idExpr + `)`
}

// openingEntry 流水描述是不是「这位客户的期初入账」。入账时描述以「<来源系统>:client#<来源客户 id>」结尾
// （transaction_records 只是前面多了「管理员调账: 」）；cl 是客户登记，$2 = 来源系统。
const openingEntry = `COALESCE(x.description, '') LIKE '%' || $2::text || ':client#' || cl.source_id`

// notOpening 这条流水不是本任务任何一位老客户的期初入账。几个老客户可能并进同一个账号，要和指向它的所有登记比。
func notOpening(tenantExpr string) string {
	return `NOT EXISTS (SELECT 1 FROM migration_links cl WHERE cl.job_id = $1 AND cl.source_table = 'client'
		AND cl.target_table = 'tenants' AND cl.target_id = ` + tenantExpr + ` AND ` + openingEntry + `)`
}

type rollbackProbe struct {
	kind, title string
	// sql 每行一条新数据：label（给人看的一句话）、n（条数）
	sql string
}

func rollbackProbes() []rollbackProbe {
	var (
		tenants   = created("tenants")
		instances = created("service_instances")
		orders    = created("orders")
		tickets   = created("tickets")
		products  = created("products")
		users     = `(SELECT user_id FROM tenants WHERE id IN ` + tenants + `)`
	)
	return []rollbackProbe{
		{"payment", "充值、支付单", `SELECT concat(x.payment_no, '，', x.amount, '，客户 #', x.tenant_id) AS label, 1 AS n FROM payments x
			WHERE x.tenant_id IN ` + tenants + ` OR (x.related_type = 'order' AND x.related_id IN ` + orders + `)`},
		{"balance", "余额变动（充值、扣费、调账）", `SELECT concat('客户 #', a.tenant_id, '，', x.amount, '，', x.description) AS label, 1 AS n
			FROM asset_transactions x JOIN asset_accounts a ON a.id = x.account_id
			WHERE a.tenant_id IN ` + tenants + ` AND ` + notOpening("a.tenant_id")},
		{"transaction", "交易流水", `SELECT concat('客户 #', x.tenant_id, '，', x.amount, '，', x.description) AS label, 1 AS n
			FROM transaction_records x
			WHERE x.tenant_id IN ` + tenants + ` AND ` + notOpening("x.tenant_id")},
		// 按账户合计：几个老客户并进一个账号的，每一笔单看都够扣，加起来可能不够
		{"balance_spent", "期初余额已经用掉、扣不回来", `SELECT concat('客户 #', t.tenant_id, '，当初入账 ', t.booked, '，现在余额 ', t.balance) AS label, 1 AS n FROM (
			SELECT a.tenant_id, a.balance, SUM(o.amount) AS booked, bool_or(o.amount IS NULL) AS lost
			  FROM migration_links cl JOIN asset_accounts a ON a.id = cl.target_id
			 CROSS JOIN LATERAL (SELECT SUM(x.amount) AS amount FROM asset_transactions x WHERE x.account_id = a.id AND ` + openingEntry + `) o
			 WHERE cl.job_id = $1 AND cl.kind = 'balance' GROUP BY a.id) t
			WHERE t.lost OR t.balance < t.booked`},
		{"order", "新订单", `SELECT concat(x.order_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM orders x
			WHERE x.tenant_id IN ` + tenants + ` AND ` + notMigrated("orders", "x.id")},
		{"renewal", "续费或升降配过的机器", `SELECT concat('#', x.id, ' ', x.name, '，客户 #', x.tenant_id) AS label, 1 AS n FROM service_instances x
			WHERE x.id IN ` + instances + ` AND (
			      EXISTS (SELECT 1 FROM order_items oi WHERE oi.service_instance_id = x.id AND ` + notMigrated("orders", "oi.order_id") + `)
			   OR EXISTS (SELECT 1 FROM transaction_records r WHERE r.related_type = 'renewal' AND r.related_id = x.id)
			   OR EXISTS (SELECT 1 FROM pricing_snapshots s WHERE s.service_instance_id = x.id)
			   OR EXISTS (SELECT 1 FROM invoice_items ii WHERE ii.service_instance_id = x.id))`},
		{"ticket", "新工单", `SELECT concat(x.ticket_no, ' ', x.title, '，客户 #', x.tenant_id) AS label, 1 AS n FROM tickets x
			WHERE x.tenant_id IN ` + tenants + ` AND ` + notMigrated("tickets", "x.id")},
		// 回复没有逐条登记，只能按时间：迁移写的回复用的是老系统的时间，至多是写入那一刻
		{"ticket_reply", "迁移工单上的新回复", `SELECT concat(t.ticket_no, ' ', t.title) AS label, 1 AS n FROM ticket_replies x
			JOIN tickets t ON t.id = x.ticket_id
			JOIN migration_links l ON l.job_id = $1 AND l.kind = 'created' AND l.target_table = 'tickets' AND l.target_id = x.ticket_id
			WHERE x.ticket_id IN ` + tickets + ` AND x.created_at > l.created_at + interval '1 minute'`},
		{"instance", "新开通的机器", `SELECT concat('#', x.id, ' ', x.name, '，客户 #', x.tenant_id) AS label, 1 AS n FROM service_instances x
			WHERE x.tenant_id IN ` + tenants + ` AND ` + notMigrated("service_instances", "x.id")},
		// 老系统里待开通的机器，后来在本平台开通：不产生订单和续费，撤掉的话上游那台就没人管了。
		// 到期停机、同步信息这些平台自己做的不算，不然试迁移放几天就撤不了
		{"provisioned", "在本平台开通过的机器", `SELECT concat('#', x.id, ' ', x.name, '，客户 #', x.tenant_id) AS label, 1 AS n FROM service_instances x
			WHERE x.id IN ` + instances + ` AND (
			      EXISTS (SELECT 1 FROM provision_tasks k WHERE k.service_instance_id = x.id AND k.verb = 'provision' AND (
			            k.status IN ('queued', 'running', 'polling')
			         -- 商品没有渠道时，任务也算成功，但什么都没开、还等着手工激活
			         OR (k.status = 'succeeded' AND (COALESCE(k.result->>'skipped', '') <> 'true' OR k.result->>'auto_activated' = 'true'))
			         OR (k.status = 'failed' AND k.finished_at IS NULL) -- 还会自动重试
			         OR k.result->>'upstream_called' = 'true'))         -- 没成功，但请求发到过上游，那边可能已经开出来了
			   OR EXISTS (SELECT 1 FROM instance_action_logs g WHERE g.service_instance_id = x.id AND g.action = 'activate' AND g.result = 'ok'))`},
		{"transfer", "机器过户", `SELECT concat(x.transfer_no, ' ', x.instance_name) AS label, 1 AS n FROM instance_transfers x
			WHERE x.service_instance_id IN ` + instances + ` OR x.from_tenant_id IN ` + tenants + ` OR x.to_tenant_id IN ` + tenants},
		{"product_used", "别的客户买了迁移来的商品", `SELECT concat('机器 #', x.id, ' ', x.name, '，客户 #', x.tenant_id) AS label, 1 AS n FROM service_instances x
			WHERE x.product_id IN ` + products + ` AND x.tenant_id NOT IN ` + tenants + ` AND ` + notMigrated("service_instances", "x.id") + `
			UNION ALL SELECT concat('订单 ', x.order_no, '，客户 #', x.tenant_id), 1 FROM orders x
			WHERE x.tenant_id NOT IN ` + tenants + ` AND ` + notMigrated("orders", "x.id") + `
			  AND EXISTS (SELECT 1 FROM order_items oi WHERE oi.order_id = x.id AND oi.product_id IN ` + products + `)`},
		{"invoice", "新账单", `SELECT concat(x.invoice_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM invoices x WHERE x.tenant_id IN ` + tenants},
		{"refund", "退款", `SELECT concat(x.refund_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM refunds x
			WHERE x.tenant_id IN ` + tenants + ` OR x.order_id IN ` + orders},
		{"withdrawal", "提现", `SELECT concat(x.withdraw_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM withdrawals x WHERE x.tenant_id IN ` + tenants},
		{"commission", "推广佣金", `SELECT concat(x.commission_no, '，', x.amount) AS label, 1 AS n FROM referral_commissions x
			WHERE x.referee_tenant_id IN ` + tenants + ` OR x.referrer_user_id IN ` + users},
		{"coupon", "领到的优惠券", `SELECT concat(x.code, '，客户 #', x.tenant_id) AS label, 1 AS n FROM coupons x WHERE x.tenant_id IN ` + tenants},
		{"realname", "实名认证", `SELECT concat('客户 #', x.tenant_id) AS label, 1 AS n FROM real_name_verifications x WHERE x.tenant_id IN ` + tenants + `
			UNION ALL SELECT concat('用户 #', x.r_user_id), 1 FROM "real" x WHERE x.r_user_id IN ` + users},
		{"contract", "合同", `SELECT concat(x.contract_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM contracts x WHERE x.tenant_id IN ` + tenants},
		{"fapiao", "发票申请", `SELECT concat(x.request_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM fapiao_requests x WHERE x.tenant_id IN ` + tenants},
		{"domain", "域名", `SELECT concat(x.name, '，客户 #', x.tenant_id) AS label, 1 AS n FROM domain_names x WHERE x.tenant_id IN ` + tenants},
		{"mailbox", "企业邮箱", `SELECT concat(x.domain, '，客户 #', x.tenant_id) AS label, 1 AS n FROM mail_mailboxes x WHERE x.tenant_id IN ` + tenants},
		{"icp", "备案", `SELECT concat(x.domain, '，客户 #', x.tenant_id) AS label, 1 AS n FROM icp_filings x WHERE x.tenant_id IN ` + tenants},
		{"member", "子账号", `SELECT concat('用户 #', x.user_id, '，客户 #', x.tenant_id) AS label, 1 AS n FROM tenant_members x
			WHERE x.tenant_id IN ` + tenants + ` OR x.user_id IN ` + users},
		{"reseller", "代理商", `SELECT concat(x.reseller_no, '，客户 #', x.tenant_id) AS label, 1 AS n FROM resellers x
			WHERE x.tenant_id IN ` + tenants + ` AND ` + notMigrated("resellers", "x.id")},
		// 后来的任务又往这批客户、机器、商品下面写了东西：先撤后面的，再撤这个
		{"later_migration", "后来的迁移任务写进来的数据（请先撤回那个任务）", `SELECT concat('迁移任务 #', job_id, '，', target_table, ' ', COUNT(*), ' 条') AS label, COUNT(*) AS n FROM (
			SELECT l.job_id, l.target_table FROM migration_links l JOIN service_instances x ON x.id = l.target_id
			 WHERE l.target_table = 'service_instances' AND l.job_id <> $1 AND l.kind = 'created' AND (x.tenant_id IN ` + tenants + ` OR x.product_id IN ` + products + `)
			UNION ALL SELECT l.job_id, l.target_table FROM migration_links l JOIN orders x ON x.id = l.target_id
			 WHERE l.target_table = 'orders' AND l.job_id <> $1 AND l.kind = 'created' AND (x.tenant_id IN ` + tenants + `
			   OR EXISTS (SELECT 1 FROM order_items oi WHERE oi.order_id = x.id AND (oi.product_id IN ` + products + ` OR oi.service_instance_id IN ` + instances + `)))
			UNION ALL SELECT l.job_id, l.target_table FROM migration_links l JOIN tickets x ON x.id = l.target_id
			 WHERE l.target_table = 'tickets' AND l.job_id <> $1 AND l.kind = 'created' AND x.tenant_id IN ` + tenants + `
			UNION ALL SELECT l.job_id, l.target_table FROM migration_links l JOIN legacy_records x ON x.id = l.target_id
			 WHERE l.target_table = 'legacy_records' AND l.job_id <> $1 AND l.kind = 'created' AND x.tenant_id IN ` + tenants + `
			UNION ALL SELECT l.job_id, l.target_table FROM migration_links l JOIN resellers x ON x.id = l.target_id
			 WHERE l.target_table = 'resellers' AND l.job_id <> $1 AND l.kind = 'created' AND x.tenant_id IN ` + tenants + `
			UNION ALL SELECT l.job_id, l.target_table FROM migration_links l JOIN asset_accounts x ON x.id = l.target_id
			 WHERE l.target_table = 'asset_accounts' AND l.job_id <> $1 AND l.kind = 'balance' AND x.tenant_id IN ` + tenants + `) j
			GROUP BY job_id, target_table`},
	}
}

// CheckRollback 只读地判断一条任务现在能不能撤回。真正撤回时会在事务里、锁住相关账户之后再查一遍。
func CheckRollback(ctx context.Context, j *Job) *RollbackCheck {
	chk, err := checkRollback(ctx, globals.DB.Pool, j.ID, j.SourceSystem, j.Status)
	if err != nil {
		return &RollbackCheck{ReasonCode: RollbackReasonCheckFailed, Reason: "暂时查不出能不能撤回：" + err.Error(), Blockers: []RollbackBlocker{}}
	}
	return chk
}

func refuseRollback(code, reason string) *RollbackCheck {
	return &RollbackCheck{ReasonCode: code, Reason: reason, Blockers: []RollbackBlocker{}}
}

func checkRollback(ctx context.Context, q rowQuerier, id int64, system, status string) (*RollbackCheck, error) {
	switch status {
	case entity.MigrationJobRunning, entity.MigrationJobDryRunning, entity.MigrationJobProbing:
		return refuseRollback(RollbackReasonBusy, "任务正在执行，等它结束或先取消"), nil
	case entity.MigrationJobRolledBack:
		return refuseRollback(RollbackReasonRolledBack, "这个任务已经撤回过了"), nil
	}
	var written bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM migration_links WHERE job_id = $1)`, id).Scan(&written); err != nil {
		return nil, err
	}
	if !written {
		return refuseRollback(RollbackReasonNothingWritten, "这个任务没有写进过数据，不用撤回"), nil
	}
	other, err := otherRunning(ctx, q, id, system)
	if err != nil {
		return nil, err
	}
	if other > 0 {
		return refuseRollback(RollbackReasonOtherRunning, fmt.Sprintf("同一来源的迁移任务 #%d 正在导入，等它结束再撤回", other)), nil
	}
	chk := &RollbackCheck{Blockers: []RollbackBlocker{}}
	for _, p := range rollbackProbes() {
		// 交易流水和余额变动、支付单说的是同一批钱，前两样都没查到才单独列
		if p.kind == "transaction" && len(chk.Blockers) > 0 {
			continue
		}
		b := RollbackBlocker{Kind: p.kind, Title: p.title}
		args := []any{id}
		if strings.Contains(p.sql, "$2") {
			args = append(args, system)
		}
		if err := q.QueryRow(ctx, fmt.Sprintf(`WITH x AS (%s) SELECT COALESCE(SUM(n), 0)::int, ARRAY(SELECT label FROM x LIMIT %d) FROM x`, p.sql, rollbackSampleSize), args...).
			Scan(&b.Count, &b.Samples); err != nil {
			return nil, fmt.Errorf("检查「%s」: %w", p.title, err)
		}
		if b.Count > 0 {
			chk.Blockers = append(chk.Blockers, b)
		}
	}
	chk.settle()
	return chk, nil
}

// settle 按 blockers 定结论和文案。
func (c *RollbackCheck) settle() {
	if len(c.Blockers) == 0 {
		c.Allowed, c.ReasonCode, c.Reason = true, "", ""
		return
	}
	parts := make([]string, 0, len(c.Blockers))
	for _, b := range c.Blockers {
		if b.Count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d 条", b.Title, b.Count))
		} else {
			parts = append(parts, b.Title)
		}
	}
	c.Allowed, c.ReasonCode = false, RollbackReasonNewData
	c.Reason = "迁移之后已经有了新的业务数据，撤回会把它们一起删掉，所以整批都不撤回：" + strings.Join(parts, "；")
}

// blocked 只有一类挡路数据时的错误。
func blocked(kind, title string, samples ...string) error {
	c := &RollbackCheck{Blockers: []RollbackBlocker{{Kind: kind, Title: title, Count: len(samples), Samples: samples}}}
	c.settle()
	return &RollbackBlockedError{Check: c}
}

// Rollback 撤回一批：检查没有新数据之后，删掉该任务新建的行，反向调账，登记删除。
func Rollback(ctx context.Context, id int64, operatorID int64) (*RollbackResult, error) {
	settleInterrupted(ctx)
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck
	res, err := rollbackInTx(ctx, tx, id, operatorID)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, explainRollbackErr(err)
	}
	return res, nil
}

// explainRollbackErr 把数据库的拒绝翻成人话。事务已经整体回滚，什么都没动。
func explainRollbackErr(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.Code {
	case "23503": // 外键：检查没覆盖到的表里还有数据引用着这批客户、机器或商品
		return blocked("other", "表 "+pg.TableName+" 里还有数据挂在这批客户、机器或商品下面")
	case "55P03", "40P01": // 锁等待超时 / 死锁
		return errors.New("有别的操作正在用这批数据，过一会儿再撤回")
	}
	return err
}

func rollbackInTx(ctx context.Context, tx pgx.Tx, id, operatorID int64) (*RollbackResult, error) {
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '10s'`); err != nil {
		return nil, err
	}
	var status, system string
	if err := tx.QueryRow(ctx, `SELECT status, source_system FROM migration_jobs WHERE id = $1 FOR UPDATE`, id).Scan(&status, &system); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("任务不存在")
		}
		return nil, err
	}
	// 和导入用同一把锁：命令行导入没有「导入中」状态，只看状态拦不住；反过来撤回没做完，导入也不能开始
	if free, err := lockSourceInTx(ctx, tx, system); err != nil {
		return nil, err
	} else if !free {
		return nil, &RollbackBlockedError{Check: refuseRollback(RollbackReasonOtherRunning, "同一来源有别的导入正在进行（可能是命令行在跑），等它结束再撤回")}
	}
	// 先锁住账户、机器、客户、商品再检查：正在进行的充值和下单要么已经提交（检查看得到），
	// 要么等到撤回结束（那时客户已经不在，自己失败回滚）。账户放最前，和充值、扣费的加锁顺序一致。
	for _, q := range []string{
		`SELECT 1 FROM asset_accounts WHERE tenant_id IN ` + created("tenants") + `
			OR id IN (SELECT target_id FROM migration_links WHERE job_id = $1 AND kind = 'balance') ORDER BY id FOR UPDATE`,
		`SELECT 1 FROM service_instances WHERE id IN ` + created("service_instances") + ` ORDER BY id FOR UPDATE`,
		`SELECT 1 FROM tenants WHERE id IN ` + created("tenants") + ` ORDER BY id FOR UPDATE`,
		`SELECT 1 FROM products WHERE id IN ` + created("products") + ` ORDER BY id FOR UPDATE`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return nil, err
		}
	}
	chk, err := checkRollback(ctx, tx, id, system, status)
	if err != nil {
		return nil, err
	}
	if !chk.Allowed {
		return nil, &RollbackBlockedError{Check: chk}
	}

	r := &rollbackRun{ctx: ctx, tx: tx, job: id, system: system, res: &RollbackResult{Deleted: map[string]int{}, Kept: map[string]int{}}}
	if err := r.reverseBalances(operatorID); err != nil {
		return nil, err
	}
	if err := r.deleteRows(); err != nil {
		return nil, err
	}
	if err := r.dropLinks(); err != nil {
		return nil, err
	}
	report := map[string]any{"rolled_back": r.res.Deleted, "kept": r.res.Kept, "at": time.Now().Format(time.RFC3339)}
	if _, err := tx.Exec(ctx, `UPDATE migration_jobs SET status = $2, error = '', report = $3::jsonb, finished_at = NOW(), updated_at = NOW() WHERE id = $1`,
		id, entity.MigrationJobRolledBack, jsonArg(report)); err != nil {
		return nil, err
	}
	return r.res, nil
}

type rollbackRun struct {
	ctx    context.Context
	tx     pgx.Tx
	job    int64
	system string
	res    *RollbackResult
}

// reverseBalances 把当初入的期初余额扣回去。本任务新建的客户连资金账户一起删，不用再记一笔调账，
// 只有挂在已有客户名下的才需要真的扣。
func (r *rollbackRun) reverseBalances(operatorID int64) error {
	rows, err := r.tx.Query(r.ctx, `SELECT cl.target_id, cl.source_id, a.tenant_id,
		COALESCE((SELECT SUM(x.amount) FROM asset_transactions x WHERE x.account_id = a.id AND `+openingEntry+`), 0)::text,
		a.tenant_id IN `+created("tenants")+`
		FROM migration_links cl JOIN asset_accounts a ON a.id = cl.target_id
		WHERE cl.job_id = $1 AND cl.kind = 'balance' ORDER BY cl.id DESC`, r.job, r.system)
	if err != nil {
		return err
	}
	type booking struct {
		account, client, tenant int64
		amount                  string
		ownTenant               bool
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking, error) {
		var b booking
		return b, row.Scan(&b.account, &b.client, &b.tenant, &b.amount, &b.ownTenant)
	})
	if err != nil {
		return err
	}
	for _, b := range list {
		if isZero(b.amount) {
			continue
		}
		if !b.ownTenant {
			remark := fmt.Sprintf("rollback:%s:client#%d", r.system, b.client)
			err := repo.AdminAdjustAssetAccountInTx(r.ctx, r.tx, &repo.AdjustAggregateReq{AccountId: b.account, Amount: money.Sub("0", money.Normalize(b.amount)),
				OperatorID: operatorID, Reason: "撤回迁移期初余额", Remark: &remark})
			if errors.Is(err, repo.ErrAdjustInsufficient) {
				return blocked("balance_spent", "期初余额已经用掉、扣不回来", fmt.Sprintf("客户 #%d，当初入账 %s", b.tenant, b.amount))
			}
			if err != nil {
				return fmt.Errorf("客户 #%d 的期初余额反向调账失败: %w", b.tenant, err)
			}
		}
		r.res.Deleted["balances"]++
	}
	return nil
}

// deleteRows 按依赖顺序删：先子后父。
func (r *rollbackRun) deleteRows() error {
	tenants, instances := created("tenants"), created("service_instances")
	users := `(SELECT user_id FROM tenants WHERE id IN ` + tenants + `)`
	child := func(sql string) func() error {
		return func() error { _, err := r.tx.Exec(r.ctx, sql, r.job); return err }
	}
	own := func(table, keepIf string) func() error { return func() error { return r.deleteCreated(table, keepIf) } }
	for _, step := range []func() error{
		// 平台自己记下的、不是客户业务的东西：外键会挡住删客户、删机器，一并清掉
		child(`DELETE FROM usage_records WHERE service_instance_id IN ` + instances),
		child(`DELETE FROM messages WHERE target_id IN ` + users),
		child(`DELETE FROM notification_push_records WHERE received_user_id IN ` + users),

		child(`DELETE FROM legacy_records WHERE tenant_id IN ` + tenants),
		own("legacy_records", ""),
		child(`DELETE FROM ticket_replies WHERE ticket_id IN ` + created("tickets")),
		own("tickets", ""),
		child(`DELETE FROM order_items WHERE order_id IN ` + created("orders")),
		own("orders", ""),
		child(`DELETE FROM service_instance_hosts WHERE service_instance_id IN ` + instances),
		child(`DELETE FROM service_instance_upstream_expiry WHERE service_instance_id IN ` + instances),
		child(`DELETE FROM service_instance_customer_notes WHERE service_instance_id IN ` + instances),
		own("service_instances", ""),
		own("resellers", ""),
		child(`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id IN ` + tenants + `)`),
		child(`DELETE FROM transaction_records WHERE tenant_id IN ` + tenants),
		child(`DELETE FROM asset_accounts WHERE tenant_id IN ` + tenants),
		r.deleteTenants,
		child(`DELETE FROM pricing_plans WHERE product_id IN ` + created("products")),
		child(`DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id IN ` + created("products") + `)`),
		child(`DELETE FROM spec_templates WHERE product_id IN ` + created("products")),
		own("products", ""),
		own("kb_articles", ""),
		own("announcements", ""),

		// 公共配置：后来被别的数据用上的留着，删了会让那些数据指向空处
		own("coupon_templates", `EXISTS (SELECT 1 FROM coupons u WHERE u.template_id = x.id)`),
		own("reseller_levels", `EXISTS (SELECT 1 FROM resellers u WHERE u.level_id = x.id)`),
		own("ticket_categories", `EXISTS (SELECT 1 FROM tickets u WHERE u.category_id = x.id)`),
		own("customer_groups", `EXISTS (SELECT 1 FROM tenants u WHERE u.group_id = x.id)`),
		r.deletePlaceholder,
		r.deleteCategories,
		own("provisioner_endpoints", `EXISTS (SELECT 1 FROM service_instance_hosts u WHERE u.endpoint_id = x.id)
			OR EXISTS (SELECT 1 FROM products u WHERE u.deleted_at IS NULL AND u.provision_params->>'endpoint_id' = x.id::text)`),
		own("admins", `EXISTS (SELECT 1 FROM login_records u WHERE u.admin_id = x.id) OR EXISTS (SELECT 1 FROM operation_records u WHERE u.user_id = x.id)`),
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// deleteCreated 删本任务新建的某类对象，指向它们的登记（包括别的任务认领过的）一起删。keepIf 成立的留着。
func (r *rollbackRun) deleteCreated(table, keepIf string) error {
	if !safeTable(table) {
		return fmt.Errorf("表 %s 不在可撤回的范围里", table)
	}
	cond := ""
	if keepIf != "" {
		cond = ` AND NOT (` + keepIf + `)`
	}
	rows, err := r.tx.Query(r.ctx, `DELETE FROM `+table+` x WHERE x.id IN `+created(table)+cond+` RETURNING x.id`, r.job)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	r.res.Deleted[table] += len(ids)
	_, err = r.tx.Exec(r.ctx, `DELETE FROM migration_links WHERE target_table = $1 AND target_id = ANY($2)`, table, ids)
	return err
}

// deleteTenants 租户删掉后再删用户（tenants.user_id 有外键，反过来会被拒）。
// 用户只删迁移建的：来源写在 users.extra.source。
func (r *rollbackRun) deleteTenants() error {
	rows, err := r.tx.Query(r.ctx, `SELECT user_id FROM tenants WHERE id IN `+created("tenants"), r.job)
	if err != nil {
		return err
	}
	uids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if err := r.deleteCreated("tenants", ""); err != nil {
		return err
	}
	tag, err := r.tx.Exec(r.ctx, `DELETE FROM users WHERE id = ANY($1) AND extra->>'source' = $2`, uids, r.system)
	if err != nil {
		return err
	}
	if n := int(tag.RowsAffected()); n > 0 {
		r.res.Deleted["users"] = n
	}
	return nil
}

// deletePlaceholder 占位商品没有登记，没有别的东西引用时一并清掉。
func (r *rollbackRun) deletePlaceholder() error {
	_, err := r.tx.Exec(r.ctx, `DELETE FROM products p WHERE p.code = $1
		AND NOT EXISTS (SELECT 1 FROM order_items oi WHERE oi.product_id = p.id)
		AND NOT EXISTS (SELECT 1 FROM service_instances si WHERE si.product_id = p.id)
		AND NOT EXISTS (SELECT 1 FROM pricing_plans pp WHERE pp.product_id = p.id)`, "mig-"+r.system+"-unknown")
	return err
}

// deleteCategories 分类有上下级，从最里层往外删；还有商品或下级分类的留着。
func (r *rollbackRun) deleteCategories() error {
	for {
		before := r.res.Deleted["product_categories"]
		if err := r.deleteCreated("product_categories", `EXISTS (SELECT 1 FROM products u WHERE u.category_id = x.id)
			OR EXISTS (SELECT 1 FROM product_categories u WHERE u.parent_id = x.id)`); err != nil {
			return err
		}
		if r.res.Deleted["product_categories"] == before {
			break
		}
	}
	// 兜底分类没有登记；被删过再重建时编码带 -rN 后缀（writer.freeCategoryCode）
	_, err := r.tx.Exec(r.ctx, `DELETE FROM product_categories c WHERE (c.code = $1 OR left(c.code, length($1) + 2) = $1 || '-r')
		AND NOT EXISTS (SELECT 1 FROM products p WHERE p.category_id = c.id)`, "mig-"+r.system+"-default")
	return err
}

// dropLinks 清掉本任务剩下的登记。留着没删的公共配置改记成「复用已有」：
// 再迁一次时直接接着用，不会建出第二份。
func (r *rollbackRun) dropLinks() error {
	if _, err := r.tx.Exec(r.ctx, `DELETE FROM migration_links WHERE job_id = $1 AND kind <> 'created'`, r.job); err != nil {
		return err
	}
	for _, table := range []string{"coupon_templates", "reseller_levels", "ticket_categories", "customer_groups", "product_categories", "provisioner_endpoints", "admins"} {
		tag, err := r.tx.Exec(r.ctx, `UPDATE migration_links l SET kind = 'matched' WHERE l.job_id = $1 AND l.kind = 'created' AND l.target_table = '`+table+`'
			AND EXISTS (SELECT 1 FROM `+table+` x WHERE x.id = l.target_id)`, r.job)
		if err != nil {
			return err
		}
		if n := int(tag.RowsAffected()); n > 0 {
			r.res.Kept[table] = n
		}
	}
	_, err := r.tx.Exec(r.ctx, `DELETE FROM migration_links WHERE job_id = $1 AND kind = 'created'`, r.job)
	return err
}

// safeTable 回滚只允许删这些表。
func safeTable(t string) bool {
	switch t {
	case "customer_groups", "admins", "product_categories", "provisioner_endpoints", "products", "tenants", "service_instances",
		"orders", "ticket_categories", "tickets", "legacy_records", "kb_articles", "announcements", "coupon_templates",
		"reseller_levels", "resellers":
		return true
	}
	return false
}
