package admin_role_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 商品管理 2.6.0.0 的五个权限点第一次补进库时：能删商品的拿到已删除列表 / 恢复 / 批量删除，
// 能改商品的拿到批量上下架，能看商品的拿到来源筛选项；别的不多给。两版都有。
func TestEnsureAuthorityPoints_GrantsProductManage(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	points := []string{"admin:products:deleted:get", "admin:products::restore:post", "admin:products:batch-delete:post",
		"admin:products:batch-status:post", "admin:products:upstream-sources:get"}
	// 模拟升级前：库里还没有这几个权限点
	if _, err := pool.Exec(ctx, `UPDATE menus SET deleted = true WHERE authority = ANY($1) AND deleted = false`, points); err != nil {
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
			fmt.Sprintf("pm_%s_%d", tag, ts), menu).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM roles WHERE id = $1`, id) })
		return id
	}
	deleter := mkRole("deleter", "admin:products:get", "admin:products::delete")
	editor := mkRole("editor", "admin:products:get", "admin:products::put")
	viewer := mkRole("viewer", "admin:products:get")
	other := mkRole("other", "admin:orders:get")
	has := func(role int64, auth string) bool {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, role, auth).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	EnsureAuthorityPoints(ctx, pool)
	cases := []struct {
		role int64
		auth string
		want bool
	}{
		{deleter, "admin:products:deleted:get", true}, {deleter, "admin:products::restore:post", true},
		{deleter, "admin:products:batch-delete:post", true}, {deleter, "admin:products:batch-status:post", false},
		{deleter, "admin:products:upstream-sources:get", true},
		{editor, "admin:products:batch-status:post", true}, {editor, "admin:products:batch-delete:post", false},
		{editor, "admin:products::restore:post", false}, {editor, "admin:products:upstream-sources:get", true},
		{viewer, "admin:products:upstream-sources:get", true}, {viewer, "admin:products:deleted:get", false},
		{viewer, "admin:products:batch-status:post", false},
		{other, "admin:products:upstream-sources:get", false}, {other, "admin:products:deleted:get", false},
	}
	for _, c := range cases {
		if got := has(c.role, c.auth); got != c.want {
			t.Errorf("role %d %s: got %v want %v", c.role, c.auth, got, c.want)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM menus WHERE authority = ANY($1) AND deleted = false`, points).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(points) {
		t.Fatalf("五个权限点应都补进库：%d", n)
	}
}
