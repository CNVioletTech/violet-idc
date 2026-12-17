package domain_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/service/search_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// 域名接进顶栏全局搜索（type=domain、Order 25）：只搜得到本客户的；关键词里的 _ 按字面匹配。
func TestDomainSearchSource(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var uid, tid, uid2, tid2 int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("dss_%d", ts)).Scan(&uid); err != nil {
		t.Skipf("setup: %v", err)
	}
	_ = pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'dss', 1, 1) RETURNING id`, uid).Scan(&tid)
	_ = pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("dss2_%d", ts)).Scan(&uid2)
	_ = pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'dss2', 1, 1) RETURNING id`, uid2).Scan(&tid2)
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM domain_names WHERE tenant_id IN ($1, $2)`, tid, tid2)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id IN ($1, $2)`, tid, tid2)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1, $2)`, uid, uid2)
	}()
	tag := fmt.Sprintf("dss%d", ts%1000000000)
	for _, r := range []struct {
		tenant int64
		name   string
	}{{tid, tag + "-shop.com"}, {tid, tag + "xblog.com"}, {tid2, tag + "-other.com"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO domain_names (tenant_id, name, suffix, registrar, status) VALUES ($1, $2, '.com', 'registrar_mock', 'active')`,
			r.tenant, r.name); err != nil {
			t.Fatalf("insert domain: %v", err)
		}
	}
	q := search_service.UserQuery{TenantID: tid, UserID: uid, SeesWholeTenant: true, Keyword: tag}
	groups, ret := search_service.SearchUser(ctx, q, []string{"domain"})
	if ret != code.Success || len(groups) != 1 || groups[0].Type != "domain" || len(groups[0].Items) != 2 {
		t.Fatalf("domain search: %d %+v", ret, groups)
	}
	if groups[0].Items[0].Extra["domain_id"] == nil {
		t.Fatalf("hit must carry domain_id: %+v", groups[0].Items[0])
	}
	// "_" 只匹配字面下划线：没有带下划线的域名，搜不到
	q.Keyword = tag + "_"
	if groups, _ := search_service.SearchUser(ctx, q, []string{"domain"}); len(groups) != 0 {
		t.Fatalf("wildcard must be literal: %+v", groups)
	}
	// 排在实例之后、订单之前
	types := search_service.UserTypes()
	pos := map[string]int{}
	for i, x := range types {
		pos[x.Type] = i
	}
	if !(pos["instance"] < pos["domain"] && pos["domain"] < pos["order"]) {
		t.Fatalf("domain order: %+v", types)
	}
	if n := countDomains(ctx, tid); n != 2 {
		t.Fatalf("countDomains: %d", n)
	}
}
