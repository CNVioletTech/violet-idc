package migration_service

// 撤回：刚迁完能撤干净；迁移之后有了新的业务数据就整批拒绝、一行不动；中途出错整体回滚。

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
)

// migratedSite 两个客户（甲有余额 100、一台机器、一单、一张工单，乙只有账号），走真实任务迁进来。
type migratedSite struct {
	*jobFx
	job                                   *Job
	tenant, account, host, order, ticket  int64
	product, category, group, otherTenant int64
}

func (fx *jobFx) site() oldSite {
	return oldSite{
		groups: map[int64]string{1: "分组" + fx.tag},
		clients: []oldClient{{id: 1, username: fx.tag + "a", email: fx.mail("a"), phone: fx.phone("139"), credit: "100.00", group: 1},
			{id: 2, username: fx.tag + "b", email: fx.mail("b"), phone: fx.phone("138")}},
		hosts:    []oldHost{{id: 3, client: 1, due: time.Now().AddDate(0, 1, 0)}},
		invoices: []oldInvoice{{id: 7, client: 1, host: 3, status: "Paid", paidAt: 1700000100, amount: "240.00"}},
		orders:   []oldOrder{{id: 8, client: 1, invoice: 7, status: "Active", amount: "240.00", payTime: 1700000100}},
		tickets:  []oldTicket{{id: 9, client: 1, replyAt: 1700000500}},
	}
}

func newMigratedSite(t *testing.T) *migratedSite {
	t.Helper()
	fx := newJobFx(t)
	return fx.migrate(fx.site())
}

func (fx *jobFx) migrate(s oldSite) *migratedSite {
	fx.t.Helper()
	m := &migratedSite{jobFx: fx, job: fx.run(s, ModeRun)}
	m.tenant, m.otherTenant = fx.link("client", 1), fx.link("client", 2)
	m.host, m.order, m.ticket = fx.link("host", 3), fx.link("order", 8), fx.link("ticket", 9)
	m.product, m.category, m.group = fx.link("product", oldProductID), fx.link("category", 1), fx.link("client_group", 1)
	m.account = fx.account(m.tenant)
	return m
}

// snapshot 这批数据现在的样子，拒绝撤回以后要一模一样。
func (m *migratedSite) snapshot() string {
	m.t.Helper()
	var s string
	m.one(&s, `SELECT concat_ws(' ',
		'客户', (SELECT COUNT(*) FROM tenants WHERE id IN ($1, $2)),
		'账户', (SELECT COUNT(*) FROM asset_accounts WHERE tenant_id IN ($1, $2)),
		'余额', (SELECT SUM(balance) FROM asset_accounts WHERE tenant_id IN ($1, $2)),
		'余额流水', (SELECT COUNT(*) FROM asset_transactions x JOIN asset_accounts a ON a.id = x.account_id WHERE a.tenant_id IN ($1, $2)),
		'交易流水', (SELECT COUNT(*) FROM transaction_records WHERE tenant_id IN ($1, $2)),
		'订单', (SELECT COUNT(*) FROM orders WHERE tenant_id IN ($1, $2)),
		'明细', (SELECT COUNT(*) FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE o.tenant_id IN ($1, $2)),
		'工单', (SELECT COUNT(*) FROM tickets WHERE tenant_id IN ($1, $2)),
		'回复', (SELECT COUNT(*) FROM ticket_replies WHERE ticket_id = $3),
		'机器', (SELECT COUNT(*) FROM service_instances WHERE id = $4),
		'主机', (SELECT COUNT(*) FROM service_instance_hosts WHERE service_instance_id = $4),
		'商品', (SELECT COUNT(*) FROM products WHERE id = $5),
		'计价', (SELECT COUNT(*) FROM pricing_plans WHERE product_id = $5),
		'历史', (SELECT COUNT(*) FROM legacy_records WHERE tenant_id IN ($1, $2)),
		'登记', (SELECT COUNT(*) FROM migration_links WHERE job_id = $6),
		'任务', (SELECT status FROM migration_jobs WHERE id = $6))`,
		m.tenant, m.otherTenant, m.ticket, m.host, m.product, m.job.ID)
	return s
}

// refused 断言现在撤不回，返回挡路数据的种类；详情接口的判断要和真撤时一致，而且什么都没动。
func (m *migratedSite) refused() map[string]RollbackBlocker {
	m.t.Helper()
	before := m.snapshot()
	d, err := JobDetail(m.ctx, m.job.ID)
	if err != nil {
		m.t.Fatal(err)
	}
	if d.Rollback == nil || d.Rollback.Allowed || d.Rollback.ReasonCode != RollbackReasonNewData {
		m.t.Errorf("详情接口应当说撤不回，得到 %+v", d.Rollback)
	}
	res, err := Rollback(m.ctx, m.job.ID, 1)
	var be *RollbackBlockedError
	if !errors.As(err, &be) {
		m.t.Fatalf("应当拒绝撤回，得到 res=%+v err=%v", res, err)
	}
	if after := m.snapshot(); after != before {
		m.t.Errorf("拒绝撤回以后数据变了：\n前 %s\n后 %s", before, after)
	}
	kinds := map[string]RollbackBlocker{}
	for _, b := range be.Check.Blockers {
		kinds[b.Kind] = b
		if b.Count < 1 || len(b.Samples) == 0 || !strings.Contains(be.Error(), b.Title) {
			m.t.Errorf("挡路的数据要列得出来：%+v，文案 %q", b, be.Error())
		}
	}
	if len(d.Rollback.Blockers) != len(be.Check.Blockers) {
		m.t.Errorf("详情接口和撤回接口判断不一致：%+v / %+v", d.Rollback.Blockers, be.Check.Blockers)
	}
	return kinds
}

// 对照：刚迁完、没有新数据，撤得干干净净；同一份备份能重新迁进来。
func TestRollbackRightAfterMigration(t *testing.T) {
	m := newMigratedSite(t)
	if m.job.Rollback == nil || !m.job.Rollback.Allowed || m.job.Rollback.Reason != "" {
		t.Fatalf("刚迁完应当能撤回，得到 %+v", m.job.Rollback)
	}
	// 平台自己产生的东西不算新数据：用量样本、系统推送
	var uid, admin int64
	m.one(&uid, `SELECT user_id FROM tenants WHERE id = $1`, m.tenant)
	m.one(&admin, `SELECT COALESCE(MIN(id), 0) FROM admins`)
	m.exec(`INSERT INTO usage_records (service_instance_id, metric_name, metric_value, billing_period_start, billing_period_end) VALUES ($1, 'cpu', 1, NOW(), NOW())`, m.host)
	if admin > 0 {
		m.exec(`INSERT INTO messages (type, title, creator_id, target_id) VALUES (1, 'x', $1, $2)`, admin, uid)
	}

	res, err := Rollback(m.ctx, m.job.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted["tenants"] != 2 || res.Deleted["users"] != 2 || res.Deleted["balances"] != 1 || res.Deleted["service_instances"] != 1 || res.Deleted["products"] != 1 {
		t.Errorf("撤回结果不对：%+v", res)
	}
	if got := m.snapshot(); got != "客户 0 账户 0 余额 余额流水 0 交易流水 0 订单 0 明细 0 工单 0 回复 0 机器 0 主机 0 商品 0 计价 0 历史 0 登记 0 任务 rolled_back" {
		t.Errorf("没撤干净：%s", got)
	}
	if n := m.count(`SELECT COUNT(*) FROM users WHERE username LIKE $1 || '%'`, m.tag); n != 0 {
		t.Errorf("登录账号还剩 %d 个", n)
	}
	if n := m.count(`SELECT (SELECT COUNT(*) FROM product_categories WHERE id = $1) + (SELECT COUNT(*) FROM customer_groups WHERE id = $2)`, m.category, m.group); n != 0 {
		t.Errorf("没人用的分类、分组应当删掉，还剩 %d 个", n)
	}
	if d, _ := JobDetail(m.ctx, m.job.ID); d.Rollback == nil || d.Rollback.Allowed || d.Rollback.ReasonCode != RollbackReasonRolledBack {
		t.Errorf("撤回过的任务应当说明已经撤回过，得到 %+v", d.Rollback)
	}
	if _, err := Rollback(m.ctx, m.job.ID, 1); err == nil {
		t.Error("撤回过的任务不能再撤一次")
	}

	again := m.migrate(m.site())
	if got := again.balance(again.tenant); got != "100.00" {
		t.Errorf("撤回后重新迁入，余额应为 100.00，得到 %s", got)
	}
}

func TestRollbackRefusedWhenNewDataArrived(t *testing.T) {
	now := time.Now().Format("150405.000")
	for _, c := range []struct {
		name string
		do   func(m *migratedSite)
		want []string // 应当列出来的种类
	}{
		{"充值（没有订单）", func(m *migratedSite) {
			tx, err := globals.DB.Pool.Begin(m.ctx)
			if err != nil {
				m.t.Fatal(err)
			}
			defer tx.Rollback(m.ctx) //nolint:errcheck
			if err := repo.RechargeInTx(m.ctx, tx, &repo.RechargeAggregateReq{AccountId: m.account, Amount: "500.00"}); err != nil {
				m.t.Fatal(err)
			}
			if _, err := tx.Exec(m.ctx, `INSERT INTO payments (tenant_id, payment_no, type, amount, payment_method, related_type, status, paid_at) VALUES ($1, $2, 'recharge', 500, 'alipay', 'recharge', 1, NOW())`,
				m.tenant, "P"+m.tag); err != nil {
				m.t.Fatal(err)
			}
			if err := tx.Commit(m.ctx); err != nil {
				m.t.Fatal(err)
			}
		}, []string{"payment", "balance"}},
		{"管理员给另一个没有期初余额的客户调账", func(m *migratedSite) {
			if !repo.NewAssetRepo().AdminAdjustAssetAccount(m.ctx, &repo.AdjustAggregateReq{AccountId: m.jobFx.account(m.otherTenant), Amount: "20.00", OperatorID: 1, Reason: "线下收款"}) {
				m.t.Fatal("调账失败")
			}
		}, []string{"balance"}},
		{"新订单", func(m *migratedSite) {
			m.exec(`INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'new', 0)`, m.otherTenant, "N"+m.tag)
		}, []string{"order"}},
		{"续费单", func(m *migratedSite) {
			var oid int64
			m.one(&oid, `INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'renew', 1) RETURNING id`, m.tenant, "R"+m.tag)
			m.exec(`INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot, unit_price, amount, type, billing_type)
				VALUES ($1, $2, $3, '云', '{}', '{}', 100, 100, 'renew', 'prepaid')`, oid, m.host, m.product)
		}, []string{"order", "renewal"}},
		{"自动续费只有扣款流水、没有订单", func(m *migratedSite) {
			m.exec(`UPDATE asset_accounts SET balance = balance - 30 WHERE id = $1`, m.account)
			m.exec(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description) VALUES ($1, 'debit', 30, 100, 70, 'renewal', $2, '自动续费')`, m.account, m.host)
			m.exec(`INSERT INTO transaction_records (tenant_id, type, amount, related_type, related_id, description) VALUES ($1, 'deduct', 30, 'renewal', $2, '自动续费')`, m.tenant, m.host)
		}, []string{"balance", "renewal", "balance_spent"}},
		{"新工单", func(m *migratedSite) {
			m.exec(`INSERT INTO tickets (ticket_no, tenant_id, user_id, title, content) VALUES ($1, $2, 1, '新问题', 'x')`, "K"+m.tag[len(m.tag)-6:]+now[:4], m.otherTenant)
		}, []string{"ticket"}},
		{"迁移工单上的新回复", func(m *migratedSite) {
			m.exec(`INSERT INTO ticket_replies (ticket_id, replier_type, replier_id, content, created_at) VALUES ($1, 1, 1, '还是不行', NOW() + interval '5 minutes')`, m.ticket)
		}, []string{"ticket_reply"}},
		{"新开通的机器", func(m *migratedSite) {
			m.exec(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type) VALUES ($1, $2, '新机器', '{}', 'prepaid')`, m.otherTenant, m.product)
		}, []string{"instance"}},
		{"别的客户买了迁移来的商品", func(m *migratedSite) {
			other := m.newLocalClient(m.tag+"local", "", "")
			m.exec(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type) VALUES ($1, $2, '新机器', '{}', 'prepaid')`, other, m.product)
		}, []string{"product_used"}},
		{"新账单", func(m *migratedSite) {
			m.exec(`INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, due_at) VALUES ($1, $2, NOW(), NOW(), NOW())`, m.otherTenant, "I"+m.tag)
		}, []string{"invoice"}},
		{"实名认证", func(m *migratedSite) {
			m.exec(`INSERT INTO real_name_verifications (tenant_id, provider) VALUES ($1, 'x')`, m.otherTenant)
		}, []string{"realname"}},
		{"旧实名表", func(m *migratedSite) {
			m.exec(`INSERT INTO "real" (r_user_id, r_name, r_kyc, r_times, r_status) VALUES ($1, 'x', 'x', 1, true)`, m.user(m.otherTenant))
		}, []string{"realname"}},
		{"只有交易流水", func(m *migratedSite) {
			m.exec(`INSERT INTO transaction_records (tenant_id, type, amount, description) VALUES ($1, 'recharge', 5, 'x')`, m.otherTenant)
		}, []string{"transaction"}},
		{"升降配快照", func(m *migratedSite) {
			m.exec(`INSERT INTO pricing_snapshots (service_instance_id, plan_snapshot, items_snapshot, base_price, final_price, billing_type, effective_from) VALUES ($1, '{}', '[]', 1, 1, 'prepaid', NOW())`, m.host)
		}, []string{"renewal"}},
		{"过户（对方还没接收）", func(m *migratedSite) {
			other := m.newLocalClient(m.tag+"local", "", "")
			m.exec(`INSERT INTO instance_transfers (transfer_no, service_instance_id, from_tenant_id, to_tenant_id, expires_at) VALUES ($1, $2, $3, $4, NOW() + interval '1 day')`, "TF"+m.tag, m.host, m.tenant, other)
		}, []string{"transfer"}},
		{"别的客户的订单里有迁移来的商品", func(m *migratedSite) {
			var oid int64
			m.one(&oid, `INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'new', 0) RETURNING id`, m.newLocalClient(m.tag+"local", "", ""), "PU"+m.tag)
			m.exec(`INSERT INTO order_items (order_id, product_id, product_name, specs_snapshot, pricing_snapshot, unit_price, amount, type, billing_type)
				VALUES ($1, $2, '云', '{}', '{}', 1, 1, 'new', 'prepaid')`, oid, m.product)
		}, []string{"product_used"}},
		{"退款", func(m *migratedSite) {
			var pay int64
			m.one(&pay, `INSERT INTO payments (tenant_id, payment_no, type, amount, payment_method, status) VALUES ($1, $2, 'recharge', 1, 'alipay', 4) RETURNING id`, m.otherTenant, "PR"+m.tag)
			m.exec(`INSERT INTO refunds (tenant_id, refund_no, payment_id, amount, reason) VALUES ($1, $2, $3, 1, 'x')`, m.otherTenant, "RF"+m.tag, pay)
		}, []string{"payment", "refund"}},
		{"提现", func(m *migratedSite) {
			m.exec(`INSERT INTO withdrawals (tenant_id, withdraw_no, asset_account_id, amount, method) VALUES ($1, $2, $3, 1, 'alipay')`, m.tenant, "W"+m.tag, m.account)
		}, []string{"withdrawal"}},
		{"推广佣金", func(m *migratedSite) {
			m.exec(`INSERT INTO referral_commissions (commission_no, referrer_user_id, referee_tenant_id, order_id) VALUES ($1, $2, $3, 1)`, "C"+m.tag, m.user(m.tenant), int64(1)<<40)
		}, []string{"commission"}},
		{"优惠券", func(m *migratedSite) {
			var id int64
			m.one(&id, `INSERT INTO coupon_templates (name, type, value) VALUES ($1, 'discount_amount', 1) RETURNING id`, m.tag)
			m.exec(`INSERT INTO coupons (template_id, tenant_id, code, valid_from, valid_to) VALUES ($1, $2, $3, NOW(), NOW())`, id, m.otherTenant, m.tag)
		}, []string{"coupon"}},
		{"合同", func(m *migratedSite) {
			m.exec(`INSERT INTO contracts (tenant_id, contract_no, title, content) VALUES ($1, $2, 'x', 'x')`, m.otherTenant, "CT"+m.tag)
		}, []string{"contract"}},
		{"发票申请", func(m *migratedSite) {
			m.exec(`INSERT INTO fapiao_requests (request_no, tenant_id, user_id, invoice_id) VALUES ($1, $2, 1, 1)`, "F"+m.tag, m.otherTenant)
		}, []string{"fapiao"}},
		{"域名", func(m *migratedSite) {
			m.exec(`INSERT INTO domain_names (tenant_id, name, suffix, registrar, status) VALUES ($1, $2, 'com', 'x', 'active')`, m.otherTenant, m.tag+".example.com")
		}, []string{"domain"}},
		{"企业邮箱", func(m *migratedSite) {
			m.exec(`INSERT INTO mail_mailboxes (tenant_id, provider, edition, users, years, status) VALUES ($1, 'x', 'x', 1, 1, 'active')`, m.otherTenant)
		}, []string{"mailbox"}},
		{"备案", func(m *migratedSite) {
			m.exec(`INSERT INTO icp_filings (tenant_id, domain, org_name) VALUES ($1, 'a.example.com', 'x')`, m.otherTenant)
		}, []string{"icp"}},
		{"子账号", func(m *migratedSite) {
			var u int64
			m.one(&u, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, m.tag+"sub")
			m.exec(`INSERT INTO tenant_members (tenant_id, user_id, role) VALUES ($1, $2, 'admin')`, m.otherTenant, u)
		}, []string{"member"}},
		{"代理商", func(m *migratedSite) {
			m.exec(`INSERT INTO resellers (reseller_no, tenant_id) VALUES ($1, $2)`, "RS"+m.tag, m.otherTenant)
		}, []string{"reseller"}},
		// 老系统里待开通的机器，后来在本平台开通：没有订单也没有续费，撤掉的话上游那台就没人管了
		{"在本平台开通成功", func(m *migratedSite) { m.provisionTask("provision", "succeeded", "{}") }, []string{"provisioned"}},
		{"没有渠道、点开通时直接激活了", func(m *migratedSite) {
			m.provisionTask("provision", "succeeded", `{"skipped": true, "auto_activated": true}`)
		}, []string{"provisioned"}},
		{"正在开通", func(m *migratedSite) { m.provisionTask("provision", "polling", "{}") }, []string{"provisioned"}},
		{"开通失败、等着自动重试", func(m *migratedSite) { m.provisionTask("provision", "failed", "{}") }, []string{"provisioned"}},
		{"开通失败、但请求发到过上游", func(m *migratedSite) {
			m.provisionTask("provision", "failed", `{"upstream_called": true}`)
			m.exec(`UPDATE provision_tasks SET finished_at = NOW() WHERE service_instance_id = $1`, m.host)
		}, []string{"provisioned"}},
		{"管理员手工开通", func(m *migratedSite) { m.actionLog("activate", "ok") }, []string{"provisioned"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMigratedSite(t)
			m.cleanupExtras()
			c.do(m)
			got := m.refused()
			for _, k := range c.want {
				if _, ok := got[k]; !ok {
					t.Errorf("应当列出 %s，得到 %v", k, got)
				}
			}
			if len(got) != len(c.want) {
				t.Errorf("应当只列出 %v，得到 %v", c.want, got)
			}
		})
	}
}

func (m *migratedSite) user(tenant int64) int64 {
	m.t.Helper()
	var u int64
	m.one(&u, `SELECT user_id FROM tenants WHERE id = $1`, tenant)
	return u
}

func (m *migratedSite) provisionTask(verb, status, result string) {
	m.t.Helper()
	m.exec(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, result) VALUES ($1, $2, $3, $4, $5::jsonb)`, m.host, m.tenant, verb, status, result)
}

func (m *migratedSite) actionLog(action, result string) {
	m.t.Helper()
	m.exec(`INSERT INTO instance_action_logs (service_instance_id, tenant_id, actor_type, action, result) VALUES ($1, $2, 'admin', $3, $4)`, m.host, m.tenant, action, result)
}

// cleanupExtras 夹具的通用清理里没有的表。
func (m *migratedSite) cleanupExtras() {
	m.t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM provision_tasks WHERE service_instance_id = $1 AND $2::bigint > 0 AND $3::text <> ''`,
			`DELETE FROM instance_action_logs WHERE service_instance_id = $1 AND $2::bigint > 0 AND $3::text <> ''`,
			`DELETE FROM instance_transfers WHERE service_instance_id = $1 AND $2::bigint > 0 AND $3::text <> ''`,
			`DELETE FROM referral_commissions WHERE $1::bigint > 0 AND $2::bigint > 0 AND commission_no = 'C' || $3::text`,
			`DELETE FROM contracts WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM fapiao_requests WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM domain_names WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM mail_mailboxes WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM icp_filings WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM tenant_members WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM resellers WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM "real" WHERE $1::bigint > 0 AND r_user_id = (SELECT user_id FROM tenants WHERE id = $2) AND $3::text <> ''`,
			`DELETE FROM coupons WHERE $1::bigint > 0 AND tenant_id = $2 AND $3::text <> ''`,
			`DELETE FROM coupon_templates WHERE $1::bigint > 0 AND $2::bigint > 0 AND name = $3::text`,
		} {
			if _, err := globals.DB.Pool.Exec(m.ctx, q, m.host, m.otherTenant, m.tag); err != nil {
				m.t.Logf("清理失败（忽略）%s: %v", q, err)
			}
		}
	})
}

// 对照：到期自动停机、同步信息、作废的开通任务、没有渠道所以什么都没开的、没发到上游的失败，都不是「在本平台开通过」，照旧能撤。
func TestRollbackIgnoresHousekeepingTasks(t *testing.T) {
	m := newMigratedSite(t)
	m.cleanupExtras()
	for _, verb := range []string{"suspend", "unsuspend", "sync"} {
		m.provisionTask(verb, "succeeded", "{}")
	}
	m.provisionTask("provision", "succeeded", `{"skipped": true}`) // 没有渠道，什么都没开，还等着管理员手工激活
	m.provisionTask("provision", "cancelled", "{}")
	m.provisionTask("provision", "failed", "{}")
	m.exec(`UPDATE provision_tasks SET finished_at = NOW() WHERE service_instance_id = $1 AND status = 'failed'`, m.host)
	m.actionLog("suspend", "ok")
	m.actionLog("activate", "fail")
	if _, err := Rollback(m.ctx, m.job.ID, 1); err != nil {
		t.Errorf("应当能撤回：%v", err)
	}
}

// 同一批里两个老客户并进一个账号，各有各的期初余额：刚迁完要能撤；之后真有新的余额变动照样拦。
func TestRollbackAfterClientsMerged(t *testing.T) {
	for _, c := range [][2]string{{"100.00", "60.00"}, {"100.00", "0.00"}, {"0.00", "60.00"}} {
		t.Run(c[0]+"+"+c[1], func(t *testing.T) {
			fx := newJobFx(t)
			s := oldSite{clients: []oldClient{
				{id: 1, username: fx.tag + "a", email: fx.mail("a"), phone: fx.phone("139"), credit: c[0]},
				{id: 2, username: fx.tag + "b", email: fx.mail("b"), phone: fx.phone("139"), credit: c[1]}}}
			j := fx.run(s, ModeRun)
			tenant := fx.link("client", 1)
			if tenant == 0 || tenant != fx.link("client", 2) {
				t.Fatal("前提不成立：两个人应当并进同一个账号")
			}
			if !j.Rollback.Allowed {
				t.Errorf("刚迁完、什么都没动，应当能撤回：%s", j.Rollback.Reason)
			}
			if !repo.NewAssetRepo().AdminAdjustAssetAccount(fx.ctx, &repo.AdjustAggregateReq{AccountId: fx.account(tenant), Amount: "5.00", OperatorID: 1, Reason: "线下收款"}) {
				t.Fatal("调账失败")
			}
			if d, _ := JobDetail(fx.ctx, j.ID); d.Rollback.Allowed || len(d.Rollback.Blockers) != 1 || d.Rollback.Blockers[0].Kind != "balance" || d.Rollback.Blockers[0].Count != 1 {
				t.Errorf("新的那笔调账应当列出来，而且只列它：%+v", d.Rollback)
			}
			fx.exec(`DELETE FROM asset_transactions WHERE account_id = $1 AND description LIKE '%线下收款%'`, fx.account(tenant))
			fx.exec(`DELETE FROM transaction_records WHERE tenant_id = $1 AND description LIKE '%线下收款%'`, tenant)
			if _, err := Rollback(fx.ctx, j.ID, 1); err != nil {
				t.Errorf("应当能撤回：%v", err)
			}
		})
	}
}

// 两个老客户并进同一个已有客户，他花掉一部分：够不够扣要看合计，详情说的和真撤的结果一致。
func TestRollbackBalanceSpentCountsTotal(t *testing.T) {
	for _, c := range []struct {
		spend string
		ok    bool
	}{{"0", true}, {"-40.00", false}} {
		t.Run("花掉 "+c.spend, func(t *testing.T) {
			fx := newJobFx(t)
			local := fx.newLocalClient(fx.tag+"mine", fx.mail("a"), fx.phone("139"))
			j := fx.run(oldSite{clients: []oldClient{
				{id: 1, username: fx.tag + "a", email: fx.mail("a"), credit: "100.00"},
				{id: 2, username: fx.tag + "b", phone: fx.phone("139"), credit: "60.00"}}}, ModeRun)
			if got := fx.balance(local); got != "160.00" {
				t.Fatalf("前提不成立：余额 %s", got)
			}
			if c.spend != "0" && !repo.NewAssetRepo().AdminAdjustAssetAccount(fx.ctx, &repo.AdjustAggregateReq{AccountId: fx.account(local), Amount: c.spend, OperatorID: 1, Reason: "消费"}) {
				t.Fatal("扣款失败")
			}
			d, _ := JobDetail(fx.ctx, j.ID)
			_, err := Rollback(fx.ctx, j.ID, 1)
			if d.Rollback.Allowed != c.ok || (err == nil) != c.ok {
				t.Errorf("应当能撤=%v，详情说 %v，真撤 %v", c.ok, d.Rollback.Allowed, err)
			}
			if !c.ok && (len(d.Rollback.Blockers) != 1 || !strings.Contains(d.Rollback.Blockers[0].Samples[0], "160.00")) {
				t.Errorf("要写明合计入过多少：%+v", d.Rollback.Blockers)
			}
		})
	}
}

// 正在充值（还没提交）时点撤回：要等它提交，看见这笔钱，说清楚是余额变动挡住的，钱一分不少。
func TestRollbackWaitsForRechargeInProgress(t *testing.T) {
	m := newMigratedSite(t)
	tx, err := globals.DB.Pool.Begin(m.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(m.ctx) //nolint:errcheck
	if err := repo.RechargeInTx(m.ctx, tx, &repo.RechargeAggregateReq{AccountId: m.account, Amount: "500.00"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := Rollback(m.ctx, m.job.ID, 1); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("撤回没有等充值提交：%v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if err := tx.Commit(m.ctx); err != nil {
		t.Fatal(err)
	}
	var be *RollbackBlockedError
	if err := <-done; !errors.As(err, &be) || be.Check.Blockers[0].Kind != "balance" {
		t.Errorf("应当列出那笔充值再拒绝，得到 %v", err)
	}
	if got := m.balance(m.tenant); got != "600.00" {
		t.Errorf("余额应为 600.00，得到 %s", got)
	}
}

// 后来的任务在这批客户名下补了数据：先撤后面的，再撤前面的。
func TestRollbackOrderBetweenJobs(t *testing.T) {
	m := newMigratedSite(t)
	s := m.site()
	s.hosts = append(s.hosts, oldHost{id: 4, client: 2, due: time.Now().AddDate(0, 2, 0)})
	second := m.run(s, ModeRun)
	if m.link("host", 4) == 0 {
		t.Fatal("第二次迁移没把新机器补进来")
	}
	if got := m.refused(); len(got) != 1 || !strings.Contains(got["later_migration"].Samples[0], fmt.Sprintf("#%d", second.ID)) {
		t.Errorf("应当指出是哪个后来的任务，得到 %v", got)
	}
	for _, id := range []int64{second.ID, m.job.ID} {
		if _, err := Rollback(m.ctx, id, 1); err != nil {
			t.Fatalf("按先后倒着撤应当成功，任务 %d：%v", id, err)
		}
	}
	if n := m.count(`SELECT COUNT(*) FROM tenants WHERE id = $1`, m.tenant); n != 0 {
		t.Error("客户没撤掉")
	}
}

// 撤到一半出错：前面删掉的都要回来，任务状态也不变。
func TestRollbackIsAllOrNothing(t *testing.T) {
	m := newMigratedSite(t)
	// 一张检查清单里没有的表引用着客户，删到客户那一步会被外键拒绝
	table := "zz_ref_" + m.tag
	m.exec(`CREATE TABLE ` + table + ` (tenant_id bigint REFERENCES tenants(id))`)
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(m.ctx, `DROP TABLE IF EXISTS `+table) })
	m.exec(`INSERT INTO `+table+` VALUES ($1)`, m.tenant)
	before := m.snapshot()
	_, err := Rollback(m.ctx, m.job.ID, 1)
	var be *RollbackBlockedError
	if !errors.As(err, &be) || !strings.Contains(err.Error(), table) {
		t.Fatalf("应当说清楚是哪张表挡住了，得到 %v", err)
	}
	if after := m.snapshot(); after != before {
		t.Errorf("中途失败要整体回滚：\n前 %s\n后 %s", before, after)
	}
	m.exec(`DELETE FROM ` + table)
	if _, err := Rollback(m.ctx, m.job.ID, 1); err != nil {
		t.Errorf("挡路的数据没了应当能撤回：%v", err)
	}
}

// 迁到已有客户名下的：只撤迁移带来的部分，客户自己的账号和钱不动；期初余额花掉了就拒绝。
func TestRollbackOnExistingClient(t *testing.T) {
	setup := func(t *testing.T) (*jobFx, *migratedSite, int64) {
		fx := newJobFx(t)
		local := fx.newLocalClient(fx.tag+"mine", fx.mail("a"), "")
		if !repo.NewAssetRepo().AdminAdjustAssetAccount(fx.ctx, &repo.AdjustAggregateReq{AccountId: fx.account(local), Amount: "50.00", OperatorID: 1, Reason: "自己充的"}) {
			t.Fatal("准备余额失败")
		}
		m := fx.migrate(fx.site())
		if m.tenant != local || fx.balance(local) != "150.00" {
			t.Fatalf("应当并到已有客户名下：租户 %d（已有 %d），余额 %s", m.tenant, local, fx.balance(local))
		}
		return fx, m, local
	}
	t.Run("余额还在", func(t *testing.T) {
		fx, m, local := setup(t)
		if _, err := Rollback(fx.ctx, m.job.ID, 1); err != nil {
			t.Fatal(err)
		}
		if got := fx.balance(local); got != "50.00" {
			t.Errorf("只该扣回期初的 100，余额应为 50.00，得到 %s", got)
		}
		if n := fx.count(`SELECT COUNT(*) FROM service_instances WHERE tenant_id = $1`, local); n != 0 {
			t.Errorf("迁移来的机器没撤掉，还有 %d 台", n)
		}
		// 再迁一次、再撤一次，扣回的仍然只是这一次的 100
		again := fx.migrate(fx.site())
		if _, err := Rollback(fx.ctx, again.job.ID, 1); err != nil {
			t.Fatal(err)
		}
		if got := fx.balance(local); got != "50.00" {
			t.Errorf("第二次撤回后余额应为 50.00，得到 %s", got)
		}
	})
	t.Run("期初余额花掉了", func(t *testing.T) {
		fx, m, local := setup(t)
		if !repo.NewAssetRepo().AdminAdjustAssetAccount(fx.ctx, &repo.AdjustAggregateReq{AccountId: fx.account(local), Amount: "-120.00", OperatorID: 1, Reason: "消费"}) {
			t.Fatal("扣款失败")
		}
		if got := m.refused(); len(got) != 1 || got["balance_spent"].Count != 1 {
			t.Errorf("应当说明期初余额扣不回来，得到 %v", got)
		}
	})
}

// 迁移建的分组、分类后来又被别的数据用上：留着，登记改成复用，再迁一次接着用同一个。
func TestRollbackKeepsSharedConfigInUse(t *testing.T) {
	m := newMigratedSite(t)
	other := m.newLocalClient(m.tag+"local", "", "")
	m.exec(`UPDATE tenants SET group_id = $2 WHERE id = $1`, other, m.group)
	res, err := Rollback(m.ctx, m.job.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kept["customer_groups"] != 1 || res.Deleted["customer_groups"] != 0 || m.count(`SELECT COUNT(*) FROM customer_groups WHERE id = $1`, m.group) != 1 {
		t.Errorf("还有客户在用的分组应当留着：%+v", res)
	}
	if again := m.migrate(m.site()); again.group != m.group {
		t.Errorf("再迁一次应当接着用留下来的分组 #%d，得到 #%d", m.group, again.group)
	}
}

// 没写进过数据的任务、正在跑的任务、同来源有别的任务在跑，都说得清为什么不能撤。
func TestRollbackReasons(t *testing.T) {
	fx := newJobFx(t)
	j := fx.run(fx.site(), ModeDryRun)
	if j.Rollback == nil || j.Rollback.Allowed || j.Rollback.ReasonCode != RollbackReasonNothingWritten {
		t.Errorf("只预演过的任务没有东西可撤，得到 %+v", j.Rollback)
	}
	m := fx.migrate(fx.site())
	var other int64
	fx.one(&other, `INSERT INTO migration_jobs (source_system, status) VALUES ('mofang3', 'running') RETURNING id`)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM migration_jobs WHERE id IN ($1, $2)`, other, j.ID)
	})
	if d, _ := JobDetail(fx.ctx, m.job.ID); d.Rollback.ReasonCode != RollbackReasonOtherRunning {
		t.Errorf("同来源有任务在跑时不能撤，得到 %+v", d.Rollback)
	}
	fx.exec(`UPDATE migration_jobs SET status = 'failed' WHERE id = $1`, other)
	fx.exec(`UPDATE migration_jobs SET status = 'running' WHERE id = $1`, m.job.ID)
	if d, _ := JobDetail(fx.ctx, m.job.ID); d.Rollback.ReasonCode != RollbackReasonBusy {
		t.Errorf("正在跑的任务不能撤，得到 %+v", d.Rollback)
	}
	fx.exec(`UPDATE migration_jobs SET status = 'succeeded' WHERE id = $1`, m.job.ID)
	if _, err := Rollback(fx.ctx, 1<<60, 1); err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("任务不存在要说人话，得到 %v", err)
	}
}
