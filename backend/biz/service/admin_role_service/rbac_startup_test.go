package admin_role_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
)

// 120-3（2.6.3.1）：升级后第一次启动，超管的权限点快照就要是全的。
//
// 以前启动时先清理（顺带按「条数不等」重建超管快照）、后补新权限点：重建那一刻新点还没进库、条数相等不重建，
// 补完新点快照就少了这些点，要重启第二次才补全（只影响显示：超管鉴权按角色 code 整体放行）。
// 这里造「老版本」的样子：几个新版才有的点还不在库里，超管快照和库里存活的点一一对上；跑一次启动流程后查快照。
// 顺带确认超管不受 sec-02 / sec-03 收窄的影响：批量导入的「导入」、实名全部记录照样在超管快照里。
func TestEnsureRBACAtStartup_SuperAdminSnapshotCompleteAfterOneStart(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var superID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM roles WHERE code = 'super_admin' AND deleted = false ORDER BY id LIMIT 1`).Scan(&superID); err != nil {
		t.Skipf("skip: 测试库没有超管角色: %v", err)
	}
	fresh := []string{"admin:products:upstream-batch:import:post", "admin:real-name:records:get", "admin:products:upstream-batch:catalog:get"}
	if _, err := pool.Exec(ctx, `UPDATE menus SET deleted = true WHERE authority = ANY($1) AND deleted = false`, fresh); err != nil {
		t.Fatal(err)
	}
	// 老版本的超管快照：和当时库里存活的点一一对上
	if _, err := pool.Exec(ctx, `
		UPDATE roles SET menu = (
			SELECT COALESCE(jsonb_agg(jsonb_build_object('menuId', m.id, 'authority', COALESCE(m.authority, ''), 'checked', true)), '[]'::jsonb)
			  FROM menus m WHERE m.deleted = false)
		 WHERE id = $1`, superID); err != nil {
		t.Fatal(err)
	}

	EnsureRBACAtStartup(ctx, pool)

	var snapLen, alive int
	if err := pool.QueryRow(ctx, `SELECT jsonb_array_length(menu), (SELECT COUNT(*) FROM menus WHERE deleted = false) FROM roles WHERE id = $1`, superID).Scan(&snapLen, &alive); err != nil {
		t.Fatal(err)
	}
	if snapLen != alive {
		t.Errorf("一次启动后超管快照条数应等于存活权限点条数：快照 %d，存活 %d", snapLen, alive)
	}
	for _, a := range fresh {
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, superID, a).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("一次启动后超管快照里应有新补的 %s（得到 %d 条）", a, n)
		}
	}
	// 快照和库里存活的点逐个对得上（不只是条数相等）
	var missing int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM menus m WHERE m.deleted = false
		   AND NOT EXISTS (SELECT 1 FROM roles r, jsonb_array_elements(r.menu) e
		                    WHERE r.id = $1 AND (e->>'menuId')::bigint = m.id)`, superID).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Errorf("超管快照里少了 %d 个存活权限点", missing)
	}

	// 再启动一次：快照已经是全的，不该再改（幂等）
	var before string
	_ = pool.QueryRow(ctx, `SELECT updated_at::text FROM roles WHERE id = $1`, superID).Scan(&before)
	EnsureRBACAtStartup(ctx, pool)
	var after string
	_ = pool.QueryRow(ctx, `SELECT updated_at::text FROM roles WHERE id = $1`, superID).Scan(&after)
	if before != after {
		t.Errorf("快照已经全了，再启动不该再写超管角色（updated_at %s → %s）", before, after)
	}
}
