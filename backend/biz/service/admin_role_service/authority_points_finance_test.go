package admin_role_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 审批中心的权限点第一次补进库时，授给原来有退款 / 提现 / 支付记录 / 开票对应老权限点的角色；
// 流程配置、对账是新能力，不自动授。
func TestEnsureAuthorityPoints_GrantsApprovalCenter(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	center := []string{"admin:approvals:get", "admin:approvals:::get", "admin:approval-records:get",
		"admin:approvals:::approve:post", "admin:approvals:::reject:post"}
	newer := append(append([]string{}, center...), "admin:approval-flows:get", "admin:approval-flows::put",
		"admin:reconcile:runs:get", "admin:reconcile:runs:post")
	// 模拟升级前：库里还没有这些权限点
	if _, err := pool.Exec(ctx, `UPDATE menus SET deleted = true WHERE authority = ANY($1) AND deleted = false`, newer); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UnixNano() % 1e9
	mkRole := func(tag string, auths ...string) int64 {
		menu := "["
		for i, a := range auths {
			if i > 0 {
				menu += ","
			}
			menu += fmt.Sprintf(`{"menuId":%d,"authority":%q,"checked":true}`, i+1, a)
		}
		menu += "]"
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO roles (code, name, comments, deleted, tenant_id, menu) VALUES ($1, $1, '', false, 0, $2::jsonb) RETURNING id`,
			fmt.Sprintf("ap_fin_%s_%d", tag, ts), menu).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM roles WHERE id = $1`, id) })
		return id
	}
	payout := mkRole("payout", "admin:withdrawals:get", "admin:withdrawals::approve:post")
	viewer := mkRole("viewer", "admin:refunds:get")
	other := mkRole("other", "admin:products:get")
	has := func(role int64, auth string) bool {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, role, auth).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}

	EnsureAuthorityPoints(ctx, pool)
	for _, c := range []struct {
		role int64
		auth string
		want bool
	}{
		{payout, "admin:approvals:get", true}, {payout, "admin:approvals:::get", true}, {payout, "admin:approval-records:get", true},
		// 通过 / 驳回不再自动授（安全检查第 2 条）：老角色靠路由层的替代权限点进审批中心，每一类仍按原权限点把关
		{payout, "admin:approvals:::approve:post", false}, {payout, "admin:approvals:::reject:post", false},
		{viewer, "admin:approvals:get", true}, {viewer, "admin:approvals:::approve:post", false},
		{other, "admin:approvals:get", false},
		{payout, "admin:approval-flows::put", false}, {payout, "admin:reconcile:runs:post", false},
	} {
		if got := has(c.role, c.auth); got != c.want {
			t.Errorf("角色 %d 的 %s：想要 %v，得到 %v", c.role, c.auth, c.want, got)
		}
	}
}
