package accesskey_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// akFixture 两个租户：T1（所有者 owner1 + 只读子账号 member1 + 管理员子账号 admin1），
// T2（所有者 owner2，另一个客户）。cleanup 删除全部测试数据。
type akFixture struct {
	owner1, member1, admin1, owner2 int64
	t1, t2                          int64
	cleanup                         func()
}

func setupAK(t *testing.T) *akFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	fx := &akFixture{}
	var undo []func()
	fx.cleanup = func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}
	user := func(tag string) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (username, password, status, permission) VALUES ($1, 'hash:disabled', 1, 2) RETURNING id`,
			fmt.Sprintf("ak_t_%s_%d", tag, ts)).Scan(&id); err != nil {
			fx.cleanup()
			t.Skipf("setup user: %v", err)
		}
		undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id) })
		return id
	}
	tenant := func(owner int64, tag string) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
			owner, fmt.Sprintf("ak_t_%s_%d", tag, ts)).Scan(&id); err != nil {
			fx.cleanup()
			t.Fatalf("setup tenant: %v", err)
		}
		undo = append(undo, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM api_key_policies WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM api_keys WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM tenant_audit_logs WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM resellers WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM tenant_members WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, id)
		})
		return id
	}
	fx.owner1, fx.member1, fx.admin1, fx.owner2 = user("o1"), user("m1"), user("a1"), user("o2")
	fx.t1, fx.t2 = tenant(fx.owner1, "t1"), tenant(fx.owner2, "t2")
	for _, m := range []struct {
		uid  int64
		role string
	}{{fx.member1, "readonly"}, {fx.admin1, "admin"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO tenant_members (tenant_id, user_id, role, created_by) VALUES ($1, $2, $3, $4)`,
			fx.t1, m.uid, m.role, fx.owner1); err != nil {
			fx.cleanup()
			t.Fatalf("setup member: %v", err)
		}
	}
	return fx
}

func (fx *akFixture) owner() Actor {
	return Actor{TenantID: fx.t1, UserID: fx.owner1, Role: "owner", Name: "owner1", IP: "198.51.100.1"}
}
func (fx *akFixture) member() Actor {
	return Actor{TenantID: fx.t1, UserID: fx.member1, Role: "readonly", Name: "member1", IP: "198.51.100.2"}
}
func (fx *akFixture) admin() Actor {
	return Actor{TenantID: fx.t1, UserID: fx.admin1, Role: "admin", Name: "admin1", IP: "198.51.100.3"}
}
func (fx *akFixture) other() Actor {
	return Actor{TenantID: fx.t2, UserID: fx.owner2, Role: "owner", Name: "owner2", IP: "198.51.100.4"}
}
