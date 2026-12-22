package admin_role_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 批量导入的权限点第一次补进库时，授给原来有「商品-跟随上游导入」（勾着的）的角色，别的角色不授；
// 「批量导入-导入」会顺手建分类、资源类型、挂业务线，比原来能做的事大，谁都不自动授（2.6.3.1 sec-02）。
func TestEnsureAuthorityPoints_GrantsUpstreamBatch(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	batch := []string{"admin:products:upstream-batch:endpoints:get", "admin:products:upstream-batch:catalog:get",
		"admin:products:upstream-batch:preview:post", "admin:products:upstream-batch:import:post", "admin:products:upstream-batch:jobs::get"}
	// 模拟升级前：库里还没有这几个权限点
	if _, err := pool.Exec(ctx, `UPDATE menus SET deleted = true WHERE authority = ANY($1) AND deleted = false`, batch); err != nil {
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
			fmt.Sprintf("ub_%s_%d", tag, ts), menu).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM roles WHERE id = $1`, id) })
		return id
	}
	importer := mkRole("importer", "admin:products:get", "admin:products:import-upstream:post")
	viewer := mkRole("viewer", "admin:products:get")
	unticked := mkRole("unticked", "admin:products:get", "-admin:products:import-upstream:post")
	has := func(role int64, auth string) bool {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, role, auth).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	EnsureAuthorityPoints(ctx, pool)
	const importPost = "admin:products:upstream-batch:import:post"
	for _, a := range batch {
		if a == importPost {
			continue
		}
		if !has(importer, a) {
			t.Errorf("有「跟随上游导入」的角色应自动拿到 %s", a)
		}
	}
	for _, a := range batch {
		if has(viewer, a) {
			t.Errorf("只能看商品的角色不该拿到 %s", a)
		}
		if has(unticked, a) {
			t.Errorf("「跟随上游导入」没勾着的角色不该拿到 %s", a)
		}
	}
	if has(importer, importPost) {
		t.Errorf("「批量导入-导入」比原来能做的事大，不该自动授给任何角色")
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM menus WHERE authority = ANY($1) AND deleted = false`, batch).Scan(&n); err != nil || n != len(batch) {
		t.Fatalf("五个权限点都该补进库（只是导入那个不自动授）: n=%d %v", n, err)
	}
}
