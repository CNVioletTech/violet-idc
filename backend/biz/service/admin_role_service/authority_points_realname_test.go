package admin_role_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 「实名记录-查看」第一次补进库时，只授给原来同时有「实名待审-查看」和「租户-查看」（都勾着）的角色——
// 全部记录是所有客户的实名资料，可见范围不能比原来大（2.6.3.1 sec-03）；「租户-设置实名状态」不自动授给任何角色。
func TestEnsureAuthorityPoints_GrantsRealNameRecords(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	records, setStatus := "admin:real-name:records:get", "admin:tenants::real-name-status:post"
	// 模拟升级前：库里还没有这两个权限点
	if _, err := pool.Exec(ctx, `UPDATE menus SET deleted = true WHERE authority = ANY($1) AND deleted = false`, []string{records, setStatus}); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UnixNano() % 1e9
	mkRole := func(tag string, auths ...string) int64 {
		menu := "["
		for i, a := range auths {
			if i > 0 {
				menu += ","
			}
			// 前面带「-」的表示角色快照里有、但取消了勾选
			checked := true
			if a[0] == '-' {
				a, checked = a[1:], false
			}
			menu += fmt.Sprintf(`{"menuId":%d,"authority":%q,"checked":%v}`, i+1, a, checked)
		}
		menu += "]"
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO roles (code, name, comments, deleted, tenant_id, menu) VALUES ($1, $1, '', false, 0, $2::jsonb) RETURNING id`,
			fmt.Sprintf("rn_%s_%d", tag, ts), menu).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM roles WHERE id = $1`, id) })
		return id
	}
	// 能看待审、也能看客户列表：原来就看得到全部客户（客户列表里实名信息打码），补授
	reviewer := mkRole("reviewer", "admin:real-name:pending:get", "admin:real-name::approve:post", "admin:tenants:get", "admin:tenants::put")
	// 只管审核、看不了客户列表：原来只看得到待审的几个人，不补授
	pendingOnly := mkRole("pending_only", "admin:real-name:pending:get", "admin:real-name::approve:post", "admin:tenants::put")
	// 待审那一项取消了勾选：不算有
	unticked := mkRole("unticked", "-admin:real-name:pending:get", "admin:tenants:get")
	other := mkRole("other", "admin:tenants:get", "admin:tenants::put")
	has := func(role int64, auth string) bool {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, role, auth).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	EnsureAuthorityPoints(ctx, pool)
	if !has(reviewer, records) {
		t.Errorf("同时有「实名待审-查看」「租户-查看」的角色应自动拿到 %s", records)
	}
	if has(pendingOnly, records) {
		t.Errorf("只有「实名待审-查看」、看不了客户列表的角色不该拿到 %s（可见范围会变大）", records)
	}
	if has(unticked, records) {
		t.Errorf("「实名待审-查看」没勾着的角色不该拿到 %s", records)
	}
	if has(other, records) {
		t.Errorf("没有「实名待审-查看」的角色不该拿到 %s", records)
	}
	for _, r := range []int64{reviewer, pendingOnly, unticked, other} {
		if has(r, setStatus) {
			t.Errorf("「租户-设置实名状态」不该自动授给已有角色（role %d）", r)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM menus WHERE authority = ANY($1) AND deleted = false`, []string{records, setStatus}).Scan(&n); err != nil || n != 2 {
		t.Fatalf("两个权限点都该补进库: n=%d %v", n, err)
	}
}
