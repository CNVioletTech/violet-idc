package admin_role_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 新权限点从老权限点拆出来时（业务线「改渠道归属」← 产品线「修改」），第一次补进库就授给原来有老权限点的角色；
// 之后管理员取消勾选的，再启动不会被勾回去。
func TestEnsureAuthorityPoints_GrantsImplied(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	const newAuth, oldAuth = "admin:product-lines:channels::put", "admin:product-lines::put"

	// 模拟升级前：库里还没有新权限点
	if _, err := pool.Exec(ctx, `UPDATE menus SET deleted = true WHERE authority = $1 AND deleted = false`, newAuth); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UnixNano()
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
			fmt.Sprintf("ap_t_%s_%d", tag, ts), menu).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM roles WHERE id = $1`, id) })
		return id
	}
	editor := mkRole("editor", "admin:product-lines:get", oldAuth)
	viewer := mkRole("viewer", "admin:product-lines:get")
	has := func(role int64) int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, role, newAuth).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	EnsureAuthorityPoints(ctx, pool)
	if has(editor) != 1 || has(viewer) != 0 {
		t.Fatalf("first run: editor=%d viewer=%d", has(editor), has(viewer))
	}
	// 再启动一次：不重复授
	EnsureAuthorityPoints(ctx, pool)
	if has(editor) != 1 {
		t.Fatalf("second run duplicated: %d", has(editor))
	}
	// 管理员取消勾选之后，再启动不会被勾回去
	if _, err := pool.Exec(ctx, `UPDATE roles SET menu = (SELECT jsonb_agg(e) FROM jsonb_array_elements(menu) e WHERE e->>'authority' <> $2) WHERE id = $1`, editor, newAuth); err != nil {
		t.Fatal(err)
	}
	EnsureAuthorityPoints(ctx, pool)
	if has(editor) != 0 {
		t.Fatal("removed grant came back on restart")
	}
}
