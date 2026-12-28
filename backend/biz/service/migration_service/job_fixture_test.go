package migration_service

// 走真实入口的迁移用例夹具：写一份老财务备份文件 → 建任务 → 预演 / 执行 / 撤回。
// 需要真实数据库（APP_DATABASE_URL），连不上就跳过。来源 id 每次随机错开，同一个库可以反复跑。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

type (
	oldClient struct {
		id                             int64 // 夹具内的小编号，写进备份时加上 fx.base
		username, email, phone, credit string
		group                          int64
	}
	oldHost struct {
		id, client int64
		due        time.Time
	}
	oldInvoice struct {
		id, client, host int64
		status, kind     string
		paidAt           int64
		amount           string
	}
	oldOrder struct {
		id, client, invoice int64
		status, amount      string
		payTime             int64
	}
	oldTicket struct {
		id, client int64
		replyAt    int64
	}
	oldSite struct {
		groups   map[int64]string
		clients  []oldClient
		hosts    []oldHost
		invoices []oldInvoice
		orders   []oldOrder
		tickets  []oldTicket
	}
)

type jobFx struct {
	t    *testing.T
	ctx  context.Context
	n    int64
	base int64
	tag  string
}

const oldProductID = 5

func newJobFx(t *testing.T) *jobFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	n := time.Now().UnixNano() % 1e9
	fx := &jobFx{t: t, ctx: context.Background(), n: n, base: n * 100, tag: fmt.Sprintf("mj%d", n)}
	t.Cleanup(fx.cleanup)
	return fx
}

// phone 每次不同的合法手机号。
func (fx *jobFx) phone(prefix string) string { return prefix + fmt.Sprintf("%08d", fx.n%1e8) }
func (fx *jobFx) mail(name string) string    { return fx.tag + name + "@example.com" }

func (fx *jobFx) write(s oldSite) string {
	fx.t.Helper()
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	p("CREATE TABLE `shd_client_groups` (`id` int(11), `group_name` varchar(50), `discount` int(11));")
	for id, name := range s.groups {
		p("INSERT INTO `shd_client_groups` VALUES (%d,'%s',100);", fx.base+id, name)
	}
	p("CREATE TABLE `shd_clients` (`id` int(11), `username` varchar(50), `email` varchar(100), `phonenumber` varchar(20), `credit` decimal(10,2), `status` tinyint(1), `create_time` int(11), `groupid` int(11));")
	for _, c := range s.clients {
		g := int64(0)
		if c.group > 0 {
			g = fx.base + c.group
		}
		p("INSERT INTO `shd_clients` VALUES (%d,'%s','%s','%s',%s,1,1700000000,%d);", fx.base+c.id, c.username, c.email, c.phone, firstNonBlank(c.credit, "0.00"), g)
	}
	pid := fx.base + oldProductID
	p("CREATE TABLE `shd_product_groups` (`id` int(11), `name` varchar(100));")
	p("INSERT INTO `shd_product_groups` VALUES (%d,'分组 %s');", fx.base+1, fx.tag)
	p("CREATE TABLE `shd_products` (`id` int(11), `type` varchar(20), `gid` int(11), `name` varchar(100), `pay_type` text);")
	p("INSERT INTO `shd_products` VALUES (%d,'cloud',%d,'云 %s','{\\\"pay_type\\\":\\\"recurring\\\"}');", pid, fx.base+1, fx.tag)
	p("CREATE TABLE `shd_pricing` (`id` int(11), `type` enum('product','configoptions'), `currency` int(11), `relid` int(11), `monthly` decimal(10,2), `annually` decimal(10,2));")
	p("INSERT INTO `shd_pricing` VALUES (%d,'product',1,%d,100.00,1000.00);", pid, pid)
	p("CREATE TABLE `shd_host` (`id` int(11), `uid` int(11), `productid` int(11), `regdate` int(11), `domain` varchar(100), `amount` decimal(10,2), `billingcycle` text, `nextduedate` int(11), `domainstatus` varchar(20), `dedicatedip` text, `create_time` int(11));")
	for _, h := range s.hosts {
		p("INSERT INTO `shd_host` VALUES (%d,%d,%d,1700000000,'srv%d',1000.00,'annually',%d,'Active','192.0.2.10',1700000000);", fx.base+h.id, fx.base+h.client, pid, h.id, h.due.Unix())
	}
	p("CREATE TABLE `shd_invoice_items` (`id` int(11), `invoice_id` int(11), `rel_id` int(11), `type` varchar(20), `description` text, `amount` decimal(10,2));")
	p("CREATE TABLE `shd_invoices` (`id` int(11), `uid` int(11), `invoice_num` varchar(50), `type` varchar(20), `status` varchar(20), `subtotal` decimal(10,2), `total` decimal(10,2), `payment` varchar(50), `create_time` int(11), `due_time` int(11), `paid_time` int(11));")
	for _, v := range s.invoices {
		p("INSERT INTO `shd_invoices` VALUES (%d,%d,'%d','%s','%s',%s,%s,'alipay',1700000000,1700000000,%d);", fx.base+v.id, fx.base+v.client, fx.base+v.id, firstNonBlank(v.kind, "product"), v.status, v.amount, v.amount, v.paidAt)
		itemType := "host"
		if v.kind == "renew" {
			itemType = "renew"
		}
		p("INSERT INTO `shd_invoice_items` VALUES (%d,%d,%d,'%s','云服务器',%s);", fx.base+v.id, fx.base+v.id, fx.base+v.host, itemType, v.amount)
	}
	p("CREATE TABLE `shd_orders` (`id` int(11), `uid` int(11), `ordernum` varchar(50), `status` varchar(20), `pay_time` int(11), `create_time` int(11), `amount` decimal(10,2), `payment` varchar(50), `invoiceid` int(11), `notes` varchar(255));")
	for _, o := range s.orders {
		inv := int64(0)
		if o.invoice > 0 {
			inv = fx.base + o.invoice
		}
		p("INSERT INTO `shd_orders` VALUES (%d,%d,'%d','%s',%d,1700000000,%s,'alipay',%d,'');", fx.base+o.id, fx.base+o.client, fx.base+o.id, o.status, o.payTime, o.amount, inv)
	}
	p("CREATE TABLE `shd_ticket_status` (`id` int(11), `title` varchar(50));")
	p("INSERT INTO `shd_ticket_status` VALUES (1,'打开'),(4,'已关闭');")
	p("CREATE TABLE `shd_ticket_department` (`id` int(11), `name` varchar(50), `hidden` tinyint(1));")
	p("INSERT INTO `shd_ticket_department` VALUES (%d,'部门 %s',0);", fx.base+1, fx.tag)
	p("CREATE TABLE `shd_ticket` (`id` int(11), `tid` varchar(20), `dptid` int(11), `uid` int(11), `host_id` int(11), `title` varchar(100), `content` text, `status` int(11), `priority` varchar(20), `admin_id` tinyint(1), `attachment` text, `last_reply_time` int(11), `create_time` int(11), `star` tinyint(1));")
	p("CREATE TABLE `shd_ticket_reply` (`id` int(11), `tid` int(11), `uid` int(11), `create_time` int(11), `content` text, `admin` varchar(50), `admin_id` int(11), `attachment` text);")
	for _, k := range s.tickets {
		p("INSERT INTO `shd_ticket` VALUES (%d,'T%d',%d,%d,0,'老工单','内容',1,'high',0,'',%d,1700000400,5);", fx.base+k.id, fx.base+k.id, fx.base+1, fx.base+k.client, k.replyAt)
		p("INSERT INTO `shd_ticket_reply` VALUES (%d,%d,%d,%d,'老回复','',0,'');", fx.base+k.id, fx.base+k.id, fx.base+k.client, k.replyAt)
	}
	f := filepath.Join(fx.t.TempDir(), "backup.sql")
	if err := os.WriteFile(f, []byte(b.String()), 0o600); err != nil {
		fx.t.Fatal(err)
	}
	return f
}

// run 建任务并跑到结束。
func (fx *jobFx) run(s oldSite, mode Mode) *Job {
	fx.t.Helper()
	j, err := CreateJob(fx.ctx, fx.write(s), "mofang3", "测试来源", 1, DefaultOptions())
	if err != nil {
		fx.t.Fatal(err)
	}
	return fx.start(j.ID, mode)
}

func (fx *jobFx) start(id int64, mode Mode) *Job {
	fx.t.Helper()
	if err := Start(fx.ctx, id, mode, 1); err != nil {
		fx.t.Fatal(err)
	}
	j := fx.wait(id)
	if want := map[Mode]string{ModeRun: "succeeded", ModeDryRun: "dry_run_done", ModeProbe: "probed"}[mode]; j.Status != want {
		fx.t.Fatalf("任务状态 %s（想要 %s）：%s", j.Status, want, j.Error)
	}
	return j
}

func (fx *jobFx) wait(id int64) *Job {
	fx.t.Helper()
	for i := 0; i < 3000; i++ { // 开 -race 时密码哈希很慢
		if _, ok := running.Load(id); !ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	j, err := JobDetail(fx.ctx, id)
	if err != nil {
		fx.t.Fatal(err)
	}
	return j
}

// link 来源对象登记到的本地 id，没有登记返回 0。
func (fx *jobFx) link(table string, src int64) int64 {
	var id int64
	_ = globals.DB.Pool.QueryRow(fx.ctx, `SELECT target_id FROM migration_links WHERE source_system = 'mofang3' AND source_table = $1 AND source_id = $2`,
		table, fx.base+src).Scan(&id)
	return id
}

func (fx *jobFx) one(dst any, sql string, args ...any) {
	fx.t.Helper()
	if err := globals.DB.Pool.QueryRow(fx.ctx, sql, args...).Scan(dst); err != nil {
		fx.t.Fatalf("%s: %v", sql, err)
	}
}

func (fx *jobFx) count(sql string, args ...any) int {
	fx.t.Helper()
	var n int
	fx.one(&n, sql, args...)
	return n
}

func (fx *jobFx) exec(sql string, args ...any) {
	fx.t.Helper()
	if _, err := globals.DB.Pool.Exec(fx.ctx, sql, args...); err != nil {
		fx.t.Fatalf("%s: %v", sql, err)
	}
}

func (fx *jobFx) balance(tenant int64) string {
	fx.t.Helper()
	var s string
	fx.one(&s, `SELECT COALESCE(SUM(balance), 0)::numeric(12,2)::text FROM asset_accounts WHERE tenant_id = $1`, tenant)
	return s
}

func (fx *jobFx) account(tenant int64) int64 {
	fx.t.Helper()
	var id int64
	fx.one(&id, `SELECT id FROM asset_accounts WHERE tenant_id = $1 AND type = 'cash'`, tenant)
	return id
}

// newLocalClient 本平台自己的客户（不是迁移来的），返回租户 id。
func (fx *jobFx) newLocalClient(username, email, phone string) int64 {
	fx.t.Helper()
	var uid, tid int64
	fx.one(&uid, `INSERT INTO users (username, nickname, password, email, phone, status, permission, extra, created_at, updated_at)
		VALUES ($1, $1, 'x', NULLIF($2, ''), NULLIF($3, ''), 1, 2, '{}'::jsonb, NOW(), NOW()) RETURNING id`, username, email, phone)
	fx.one(&tid, `INSERT INTO tenants (user_id, name, type, status, currency, created_at, updated_at) VALUES ($1, $2, 1, 1, 'CNY', NOW(), NOW()) RETURNING id`, uid, username)
	fx.exec(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount, total_recharged, total_consumed, credit_limit, priority, status, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金账户', 0, 0, 0, 0, 0, 0, 1, NOW(), NOW())`, tid)
	return tid
}

// issues 报告里某一类问题的条数和文案。
func (fx *jobFx) issues(j *Job, match func(level, entity, code, msg string, src int64) bool) []string {
	var out []string
	list, _ := j.Report["issues"].([]any)
	for _, v := range list {
		m, _ := v.(map[string]any)
		str := func(k string) string { s, _ := m[k].(string); return s }
		src, _ := m["src_id"].(float64)
		if match(str("level"), str("entity"), str("code"), str("message"), int64(src)-fx.base) {
			out = append(out, str("message"))
		}
	}
	return out
}

func (fx *jobFx) cleanup() {
	ctx, pool := context.Background(), globals.DB.Pool
	users := `(SELECT id FROM users WHERE username LIKE $1 || '%' OR email LIKE $1 || '%')`
	tenants := `(SELECT id FROM tenants WHERE user_id IN ` + users + `)`
	products := `(SELECT id FROM products WHERE name LIKE '%' || $1 || '%')`
	lo, hi := fx.base, fx.base+100
	for _, q := range []string{
		`DELETE FROM coupons WHERE tenant_id IN ` + tenants,
		`DELETE FROM refunds WHERE tenant_id IN ` + tenants,
		`DELETE FROM withdrawals WHERE tenant_id IN ` + tenants,
		`DELETE FROM payments WHERE tenant_id IN ` + tenants,
		`DELETE FROM invoices WHERE tenant_id IN ` + tenants,
		`DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE tenant_id IN ` + tenants + `)`,
		`DELETE FROM orders WHERE tenant_id IN ` + tenants,
		`DELETE FROM ticket_replies WHERE ticket_id IN (SELECT id FROM tickets WHERE tenant_id IN ` + tenants + `)`,
		`DELETE FROM tickets WHERE tenant_id IN ` + tenants,
		`DELETE FROM legacy_records WHERE tenant_id IN ` + tenants,
		`DELETE FROM real_name_verifications WHERE tenant_id IN ` + tenants,
		`DELETE FROM usage_records WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id IN ` + tenants + `)`,
		`DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id IN ` + tenants + `)`,
		`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id IN ` + tenants + `)`,
		`DELETE FROM service_instances WHERE tenant_id IN ` + tenants,
		`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id IN ` + tenants + `)`,
		`DELETE FROM transaction_records WHERE tenant_id IN ` + tenants,
		`DELETE FROM asset_accounts WHERE tenant_id IN ` + tenants,
		`WITH t AS (DELETE FROM tenants WHERE user_id IN ` + users + ` RETURNING user_id) DELETE FROM users WHERE id IN (SELECT user_id FROM t)`,
		`DELETE FROM users WHERE username LIKE $1 || '%'`,
		`DELETE FROM pricing_plans WHERE product_id IN ` + products,
		`DELETE FROM products WHERE name LIKE '%' || $1 || '%'`,
		`DELETE FROM product_categories WHERE name LIKE '%' || $1 || '%'`,
		`DELETE FROM ticket_categories WHERE name LIKE '%' || $1 || '%'`,
		`DELETE FROM customer_groups WHERE name LIKE '%' || $1 || '%'`,
	} {
		if _, err := pool.Exec(ctx, q, fx.tag); err != nil {
			fx.t.Logf("清理失败（忽略）%s: %v", q, err)
		}
	}
	_, _ = pool.Exec(ctx, `DELETE FROM migration_jobs WHERE id IN (SELECT job_id FROM migration_links WHERE source_system = 'mofang3' AND source_id BETWEEN $1 AND $2)`, lo, hi)
	_, _ = pool.Exec(ctx, `DELETE FROM migration_links WHERE source_system = 'mofang3' AND source_id BETWEEN $1 AND $2`, lo, hi)
}
