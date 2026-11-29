package service_instance_service

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
)

// readInstanceState 取测试断言用的实例状态
func readInstanceState(t *testing.T, id int64) (specsJSON, price string, hasPending bool) {
	t.Helper()
	err := globals.DB.Pool.QueryRow(context.Background(), `
		SELECT COALESCE(specs::text, ''), current_price::numeric::text,
		       COALESCE(extra ? 'pending_specs', false)
		FROM service_instances WHERE id = $1`, id).Scan(&specsJSON, &price, &hasPending)
	if err != nil {
		t.Fatalf("read instance state: %v", err)
	}
	return specsJSON, price, hasPending
}

func TestApplyPendingSpecs(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()
	ctx := context.Background()
	r := repo.NewServiceInstanceRepo()

	// 未降配时：无 pending 价、apply 是空操作
	if p := PendingPrice(ctx, fx.instanceId); p != "" {
		t.Fatalf("无降配时 PendingPrice 应为空, got %q", p)
	}
	if ApplyPendingSpecs(ctx, fx.instanceId) {
		t.Fatalf("无 pending 时 apply 应返回 false")
	}

	// 降配暂存：cpu 2→1，下周期价 9.99→5.50
	if !r.DowngradeServiceInstance(ctx, fx.instanceId, map[string]any{"cpu": 1}, "5.50") {
		t.Fatalf("DowngradeServiceInstance failed")
	}
	specs, price, pending := readInstanceState(t, fx.instanceId)
	if !pending {
		t.Fatalf("降配后应有 pending_specs")
	}
	if specs != `{"cpu": 2}` && specs != `{"cpu":2}` {
		t.Fatalf("降配后规格应保持不变（下周期生效）, got %s", specs)
	}
	if price != "9.99" {
		t.Fatalf("降配后现价应保持 9.99, got %s", price)
	}
	if p := PendingPrice(ctx, fx.instanceId); p != "5.50" {
		t.Fatalf("PendingPrice = %q, want 5.50", p)
	}

	// 周期滚动点：切换生效
	if !ApplyPendingSpecs(ctx, fx.instanceId) {
		t.Fatalf("有 pending 时 apply 应返回 true")
	}
	specs, price, pending = readInstanceState(t, fx.instanceId)
	if pending {
		t.Fatalf("apply 后 pending 应清除")
	}
	if specs != `{"cpu": 1}` && specs != `{"cpu":1}` {
		t.Fatalf("apply 后规格应为降配值, got %s", specs)
	}
	if price != "5.50" {
		t.Fatalf("apply 后现价应为 5.50, got %s", price)
	}

	// 幂等：重复 apply 是空操作
	if ApplyPendingSpecs(ctx, fx.instanceId) {
		t.Fatalf("重复 apply 应返回 false")
	}
}

func TestUpgradeClearsPendingDowngrade(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()
	ctx := context.Background()
	r := repo.NewServiceInstanceRepo()

	// 先降配暂存，再立即升配
	if !r.DowngradeServiceInstance(ctx, fx.instanceId, map[string]any{"cpu": 1}, "5.50") {
		t.Fatalf("DowngradeServiceInstance failed")
	}
	if !r.UpgradeServiceInstance(ctx, fx.instanceId, map[string]any{"cpu": 8}, "19.99") {
		t.Fatalf("UpgradeServiceInstance failed")
	}

	// 升配应作废未生效的降配，否则下周期会被旧 pending 打回去
	specs, price, pending := readInstanceState(t, fx.instanceId)
	if pending {
		t.Fatalf("升配后 pending 降配应被清除")
	}
	if specs != `{"cpu": 8}` && specs != `{"cpu":8}` {
		t.Fatalf("升配后规格应立即生效, got %s", specs)
	}
	if price != "19.99" {
		t.Fatalf("升配后现价应为 19.99, got %s", price)
	}
	if ApplyPendingSpecs(ctx, fx.instanceId) {
		t.Fatalf("升配清除 pending 后 apply 应为空操作")
	}
}
