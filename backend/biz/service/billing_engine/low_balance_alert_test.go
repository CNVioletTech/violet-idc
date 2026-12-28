package billing_engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// TestLowBalanceAlertThreshold 余额预警按「租户自设阈值优先、否则全局」选人。
// 在事务里造数、查完回滚，不留数据。需要真实 PostgreSQL，连不上时跳过。
func TestLowBalanceAlertThreshold(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Skipf("skip: begin tx failed: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	base := time.Now().UnixNano() % 1_000_000_000
	var catID, resID, pid int64
	code := fmt.Sprintf("lowbal_sql_%d", base)
	if err := tx.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ('lowbal', $1, 1, 0) RETURNING id`, code).Scan(&catID); err != nil {
		t.Fatalf("insert category: %v", err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ('lowbal', $1, 'manual', 1) RETURNING id`, code).Scan(&resID); err != nil {
		t.Fatalf("insert resource type: %v", err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'lowbal', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, catID, resID, code).Scan(&pid); err != nil {
		t.Fatalf("insert product: %v", err)
	}
	mk := func(i int64, own string, balances ...string) int64 {
		var uid, tid int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
			fmt.Sprintf("lowbal_%d_%d", base, i)).Scan(&uid); err != nil {
			t.Fatalf("insert user: %v", err)
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
			VALUES ($1, 'lowbal-test', 1, 1, 0, 0, $2::numeric) RETURNING id`,
			uid, own).Scan(&tid); err != nil {
			t.Fatalf("insert tenant: %v", err)
		}
		for _, b := range balances {
			if _, err := tx.Exec(ctx, `
				INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
				  total_recharged, total_consumed, credit_limit, priority, status)
				VALUES ($1, 'cash', 'CNY', 't', $2::numeric, 0, 0, 0, 0, 1, 1)`, tid, b); err != nil {
				t.Fatalf("insert account: %v", err)
			}
		}
		// 只提醒名下有在用机器的客户
		if _, err := tx.Exec(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type)
			VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid')`, tid, pid); err != nil {
			t.Fatalf("insert instance: %v", err)
		}
		return tid
	}
	ownHit := mk(1, "100", "30", "20") // 自设 100，合计 50 → 提醒，阈值 100
	ownMiss := mk(2, "5", "8")         // 自设 5，余额 8 → 不提醒（全局 10 不适用）
	globalHit := mk(3, "0", "8")       // 没自设，余额 8 < 全局 10 → 提醒，阈值 10
	globalMiss := mk(4, "0", "50")     // 没自设，余额 50 → 不提醒
	ownOnly := mk(5, "200", "150")     // 自设 200，余额 150 → 全局关着也提醒

	run := func(global string) map[int64]string {
		rows, err := tx.Query(ctx, lowBalanceAlertSQL, global)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		defer rows.Close()
		got := map[int64]string{}
		for rows.Next() {
			var tid, acc int64
			var total, eff string
			if err := rows.Scan(&tid, &total, &acc, &eff); err != nil {
				t.Fatalf("scan: %v", err)
			}
			got[tid] = eff
		}
		return got
	}
	num := func(s string) string { // 100.00 / 10 → 去掉尾随的小数零再比
		var out string
		if err := tx.QueryRow(ctx, `SELECT trim_scale($1::numeric)::text`, s).Scan(&out); err != nil {
			t.Fatalf("normalize: %v", err)
		}
		return out
	}

	got := run("10.00")
	for tid, want := range map[int64]string{ownHit: "100", globalHit: "10", ownOnly: "200"} {
		eff, ok := got[tid]
		if !ok {
			t.Errorf("tenant %d 应该被提醒", tid)
		} else if num(eff) != want {
			t.Errorf("tenant %d 阈值 = %s，want %s", tid, eff, want)
		}
	}
	for _, tid := range []int64{ownMiss, globalMiss} {
		if _, ok := got[tid]; ok {
			t.Errorf("tenant %d 不该被提醒", tid)
		}
	}

	// 全局关闭：只剩自设了阈值的
	got = run("0")
	if _, ok := got[ownHit]; !ok {
		t.Errorf("全局关闭时，自设阈值的租户仍应提醒")
	}
	if _, ok := got[ownOnly]; !ok {
		t.Errorf("全局关闭时，自设阈值的租户仍应提醒")
	}
	if _, ok := got[globalHit]; ok {
		t.Errorf("全局关闭时，没自设阈值的租户不该提醒")
	}
}
