package login_audit_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 个人中心「最近登录记录」：只能查到本人的，且不串到同名前缀、别的主体、别的管理员。
func TestListOwnRecords(t *testing.T) {
	setupCleanupEnv(t)
	ctx := context.Background()
	tag := time.Now().UnixNano()
	me := fmt.Sprintf("own_ut_%d", tag)

	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO users (username, password, nickname, status, created_at, updated_at)
		VALUES ($1, '', $1, 1, now(), now()) RETURNING id`, me).Scan(&userID); err != nil {
		t.Skipf("skip: 建测试用户失败（表结构不同？）: %v", err)
	}
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	ins := func(username, subject string, adminID any, loginType, result int, age time.Duration) {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, `
			INSERT INTO login_records (admin_id, username, ip, login_type, tenant_id, created_at, result, subject_type, os, browser, fail_reason, comments)
			VALUES ($1, $2, '10.255.0.9', $3, 0, now() - $4::interval, $5, $6, 'macOS', 'Chrome', 'password_incorrect', '管理员 x(id=1) 以该客户身份登录')
			RETURNING id`, adminID, username, loginType, fmt.Sprintf("%d seconds", int(age.Seconds())), result, subject).Scan(&id); err != nil {
			t.Fatalf("seed: %v", err)
		}
		t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM login_records WHERE id = $1`, id) })
	}
	// 本人：25 条，最新一条是代登录
	for i := 0; i < 24; i++ {
		ins(me, "user", nil, 0, 1+(i%2), time.Duration(i+2)*time.Minute)
	}
	ins(me, "user", nil, 3, 1, time.Minute)
	// 干扰：同名前缀的别人、同名的管理员主体
	ins(me+"x", "user", nil, 0, 1, 0)
	ins(me, "admin", nil, 0, 1, 0)

	got, err := ListOwnUserRecords(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != OwnRecordLimit {
		t.Fatalf("条数 = %d, want %d", len(got), OwnRecordLimit)
	}
	if got[0].LoginType != 3 || got[0].IP != "10.255.0.9" || got[0].OS != "macOS" {
		t.Errorf("第一条应是最新的代登录记录，got %+v", got[0])
	}
	for i := 1; i < len(got); i++ {
		if got[i].CreatedAt.After(got[i-1].CreatedAt) {
			t.Fatalf("没有按时间倒序：%v 在 %v 之后", got[i].CreatedAt, got[i-1].CreatedAt)
		}
	}

	// 不存在的用户：空列表而不是报错
	if none, err := ListOwnUserRecords(ctx, -1); err != nil || len(none) != 0 {
		t.Errorf("不存在的用户应返回空列表，got %d, %v", len(none), err)
	}

	// 管理员：按 admin_id，不看 user 主体的同名行
	var adminID int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM admins ORDER BY id LIMIT 1`).Scan(&adminID); err != nil {
		t.Skipf("skip: 库里没有管理员: %v", err)
	}
	before, err := ListOwnAdminRecords(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	ins("whatever", "admin", adminID, 1, 2, -time.Second) // 比现有记录都新
	after, err := ListOwnAdminRecords(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) == 0 || after[0].LoginType != 1 || after[0].Result != 2 {
		t.Errorf("管理员最新一条应是刚插的失败记录，got %+v（之前 %d 条）", after[0], len(before))
	}
}
