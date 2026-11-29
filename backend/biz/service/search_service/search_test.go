package search_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestLikePatternEscapes(t *testing.T) {
	if got := LikePattern(`50%_off\x`); got != `%50\%\_off\\x%` {
		t.Fatalf("LikePattern: %q", got)
	}
}

func groupOf(groups []Group, typ string) *Group {
	for i := range groups {
		if groups[i].Type == typ {
			return &groups[i]
		}
	}
	return nil
}

func TestSearchIsolationAndFilters(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	tag := fmt.Sprintf("srch%d", ts%1000000000)
	var undo []func()
	defer func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}()
	must := func(err error) {
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	type acct struct{ uid, tid int64 }
	mk := func(suffix string) acct {
		var a acct
		must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, email) VALUES ($1, 'x', 1, 2, $2) RETURNING id`,
			tag+suffix, tag+suffix+"@example.com").Scan(&a.uid))
		must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, company_name) VALUES ($1, $2, 1, 1, $3) RETURNING id`,
			a.uid, "客户"+suffix, tag+"公司").Scan(&a.tid))
		undo = append(undo, func() {
			for _, q := range []string{
				`DELETE FROM tickets WHERE tenant_id = $1`, `DELETE FROM invoices WHERE tenant_id = $1`,
				`DELETE FROM orders WHERE tenant_id = $1`, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`,
				`DELETE FROM service_instances WHERE tenant_id = $1`, `DELETE FROM tenants WHERE id = $1`,
			} {
				_, _ = pool.Exec(ctx, q, a.tid)
			}
			_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, a.uid)
		})
		return a
	}
	a, b := mk("a"), mk("b")
	var member int64
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, tag+"m").Scan(&member))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, member) })

	var cat, rt, prod int64
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, tag+"c").Scan(&cat))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`, tag+"rt").Scan(&rt))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, '云主机', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, rt, tag+"p").Scan(&prod))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, prod) })

	inst := func(tid int64, name, ip string) int64 {
		var id int64
		must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type) VALUES ($1, $2, $3, $4, '{}'::jsonb, 1, 'prepaid') RETURNING id`,
			tid, prod, name, fmt.Sprintf("INS%d", time.Now().UnixNano())).Scan(&id))
		if ip != "" {
			_, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, main_ip) VALUES ($1, $2)`, id, ip)
			must(err)
		}
		return id
	}
	aInst := inst(a.tid, tag+"-web", "198.51.100.77")
	inst(b.tid, tag+"-web-b", "198.51.100.78")
	inst(a.tid, "50%_off", "")
	_, err := pool.Exec(ctx, `INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'new', 0), ($3, $4, 'new', 0)`,
		a.tid, "SO"+tag+"A", b.tid, "SO"+tag+"B")
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, due_at) VALUES ($1, $2, NOW(), NOW(), NOW())`, a.tid, "INV"+tag)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO tickets (ticket_no, tenant_id, user_id, title, content) VALUES ($1, $2, $3, $4, 'x'), ($5, $2, $6, $7, 'x'), ($8, $9, $10, $11, 'x')`,
		"TK"+tag+"1", a.tid, a.uid, tag+" 所有者的工单", "TK"+tag+"2", member, tag+" 子账号的工单", "TK"+tag+"3", b.tid, b.uid, tag+" 别人的工单")
	must(err)
	var kb int64
	must(pool.QueryRow(ctx, `INSERT INTO kb_articles (category, title, content, status) VALUES ('入门', $1, 'x', 1) RETURNING id`, tag+" 如何重装系统").Scan(&kb))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM kb_articles WHERE id = $1`, kb) })

	owner := UserQuery{TenantID: a.tid, UserID: a.uid, SeesWholeTenant: true, Keyword: tag}
	groups, ret := SearchUser(ctx, owner, nil)
	if ret != code.Success {
		t.Fatalf("search: %d", ret)
	}
	if g := groupOf(groups, "instance"); g == nil || len(g.Items) != 1 || g.Items[0].Id != aInst || g.Items[0].Extra["product_line"] == "" {
		t.Fatalf("instances: %+v", g)
	}
	if g := groupOf(groups, "order"); g == nil || len(g.Items) != 1 || g.Items[0].Title != "SO"+tag+"A" {
		t.Fatalf("orders must only include own: %+v", g)
	}
	if g := groupOf(groups, "invoice"); g == nil || len(g.Items) != 1 {
		t.Fatalf("invoices: %+v", g)
	}
	if g := groupOf(groups, "ticket"); g == nil || len(g.Items) != 2 {
		t.Fatalf("owner sees both tenant tickets: %+v", g)
	}
	if g := groupOf(groups, "kb"); g == nil || len(g.Items) != 1 {
		t.Fatalf("kb: %+v", g)
	}
	// IP 搜实例
	groups, _ = SearchUser(ctx, UserQuery{TenantID: a.tid, UserID: a.uid, SeesWholeTenant: true, Keyword: "198.51.100.77"}, []string{"instance"})
	if g := groupOf(groups, "instance"); g == nil || len(g.Items) != 1 {
		t.Fatalf("by ip: %+v", groups)
	}
	// 别人的 IP 搜不到
	groups, _ = SearchUser(ctx, UserQuery{TenantID: a.tid, UserID: a.uid, SeesWholeTenant: true, Keyword: "198.51.100.78"}, nil)
	if groupOf(groups, "instance") != nil {
		t.Fatal("other tenant's ip leaked")
	}
	// 通配符被转义：搜 "%" 只命中名字里真有 % 的
	groups, _ = SearchUser(ctx, UserQuery{TenantID: a.tid, UserID: a.uid, SeesWholeTenant: true, Keyword: "%_"}, []string{"instance"})
	if g := groupOf(groups, "instance"); g == nil || len(g.Items) != 1 || g.Items[0].Title != "50%_off" {
		t.Fatalf("wildcards must be literal: %+v", groups)
	}
	// 受限子账号只搜得到自己提的工单
	groups, _ = SearchUser(ctx, UserQuery{TenantID: a.tid, UserID: member, SeesWholeTenant: false, Keyword: tag}, []string{"ticket"})
	if g := groupOf(groups, "ticket"); g == nil || len(g.Items) != 1 || g.Items[0].Title != tag+" 子账号的工单" {
		t.Fatalf("member tickets: %+v", groups)
	}
	// 关键词校验
	if _, ret := SearchUser(ctx, UserQuery{TenantID: a.tid, UserID: a.uid, Keyword: "  "}, nil); ret != code.SearchKeywordRequired {
		t.Fatalf("empty keyword: %d", ret)
	}

	// 管理端：按权限点过滤结果类型
	onlyTickets := func(auth string) bool { return auth == "admin:tickets:get" }
	groups, _ = SearchAdmin(ctx, AdminQuery{AdminID: 1, Keyword: tag}, onlyTickets, nil)
	if len(groups) != 1 || groups[0].Type != "ticket" || len(groups[0].Items) != 3 {
		t.Fatalf("admin with ticket permission only: %+v", groups)
	}
	all := func(string) bool { return true }
	groups, _ = SearchAdmin(ctx, AdminQuery{AdminID: 1, Keyword: tag + "a@example.com"}, all, []string{"customer"})
	if g := groupOf(groups, "customer"); g == nil || len(g.Items) != 1 || g.Items[0].Id != a.tid {
		t.Fatalf("admin customer by exact email: %+v", groups)
	}
	groups, _ = SearchAdmin(ctx, AdminQuery{AdminID: 1, Keyword: tag + "公司"}, all, []string{"customer"})
	if g := groupOf(groups, "customer"); g == nil || len(g.Items) != 2 {
		t.Fatalf("admin customer by company: %+v", groups)
	}
	if groups, _ := SearchAdmin(ctx, AdminQuery{AdminID: 1, Keyword: tag}, func(string) bool { return false }, nil); len(groups) != 0 {
		t.Fatalf("admin without permissions must get nothing: %+v", groups)
	}

	// 后注册的搜索源（例如域名）直接出现在结果里
	RegisterUserSource(UserSource{Type: "test_ext", Label: "扩展", Order: 25, Search: func(ctx context.Context, q UserQuery) ([]Hit, error) {
		return []Hit{{Id: q.TenantID, Title: "ext:" + q.Keyword}}, nil
	}})
	defer func() { mu.Lock(); delete(userSources, "test_ext"); mu.Unlock() }()
	groups, _ = SearchUser(ctx, owner, []string{"test_ext", "instance"})
	if len(groups) != 2 || groups[0].Type != "instance" || groups[1].Type != "test_ext" || groups[1].Items[0].Type != "test_ext" {
		t.Fatalf("registered source: %+v", groups)
	}
}
