package pvecloudhook

// 真库测试：验签 + 事件落库（主机行 / 操作日志）+ 去重。数据库不可用时跳过。

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/biz/service/pvecloudhook_service"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

type hookFixture struct {
	userID, tenantID, categoryID, resourceTypeID, productID, instanceID, endpointID int64
	externalID, secret                                                              string
	cleanup                                                                         func()
}

func setupHookFixture(t *testing.T) *hookFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	fx := &hookFixture{externalID: fmt.Sprintf("pvc-inst-%d", ts), secret: fmt.Sprintf("whsec-%d", ts)}
	var steps []func()
	fail := func(msg string, err error) {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
		if err != nil {
			t.Skipf("setup: %s: %v", msg, err)
		}
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, $2, 1, 2) RETURNING id`,
		fmt.Sprintf("pvc_hook_user_%d", ts), "hash:disabled").Scan(&fx.userID); err != nil {
		fail("user", err)
	}
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userID) })
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`, fx.userID, fmt.Sprintf("pvc_hook_tenant_%d", ts)).Scan(&fx.tenantID); err != nil {
		fail("tenant", err)
	}
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, fx.tenantID) })
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $2, 1, 0) RETURNING id`,
		fmt.Sprintf("pvc_hook_cat_%d", ts), fmt.Sprintf("pvc_hook_cat_%d", ts)).Scan(&fx.categoryID); err != nil {
		fail("category", err)
	}
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, fx.categoryID) })
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $2, 'pvecloud', 1) RETURNING id`,
		fmt.Sprintf("pvc_hook_rt_%d", ts), fmt.Sprintf("pvc_hook_rt_%d", ts)).Scan(&fx.resourceTypeID); err != nil {
		fail("resource type", err)
	}
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, fx.resourceTypeID) })
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
		 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, 0, 1, 999, true, 1) RETURNING id`,
		fx.categoryID, fx.resourceTypeID, "pvc_hook_product", fmt.Sprintf("pvc_hook_p_%d", ts), `["prepaid"]`, `["monthly"]`).Scan(&fx.productID); err != nil {
		fail("product", err)
	}
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, fx.productID) })
	now := time.Now()
	if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type,
		 billing_cycle, current_price, auto_renew, purchased_at, expires_at, next_billing_at)
		 VALUES ($1, $2, $3, '{"cpu":2}'::jsonb, 0, 'prepaid', 'monthly', '9.99', false, $4, $5, $5) RETURNING id`,
		fx.tenantID, fx.productID, fmt.Sprintf("pvc_hook_inst_%d", ts), now, now.AddDate(0, 1, 0)).Scan(&fx.instanceID); err != nil {
		fail("service_instance", err)
	}
	steps = append(steps, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1`, fx.instanceID)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, fx.instanceID)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, fx.instanceID)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, external_id, provision_status, raw)
		 VALUES ($1, 'pvecloud', $2, 'provisioning', '{"taskid":"task-1"}'::jsonb)`, fx.instanceID, fx.externalID); err != nil {
		fail("host", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled)
		 VALUES ('pvecloud', $1, $2::jsonb, true) RETURNING id`,
		fmt.Sprintf("pvc_hook_ep_%d", ts), fmt.Sprintf(`{"base_url":"https://pve.test","api_key":"pvk_x","webhook_secret":%q}`, fx.secret)).Scan(&fx.endpointID); err != nil {
		fail("endpoint", err)
	}
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM provisioner_endpoints WHERE id = $1`, fx.endpointID) })
	fx.cleanup = func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	}
	return fx
}

func hookEngine() *route.Engine {
	r := route.NewEngine(config.NewOptions([]config.Option{}))
	Register(r)
	return r
}

func deliver(r *route.Engine, secret, event, delivery string, ts int64, payload map[string]any) (int, map[string]any) {
	body, _ := sonic.Marshal(payload)
	tsStr := strconv.FormatInt(ts, 10)
	w := ut.PerformRequest(r, "POST", "/pvecloud/webhook", &ut.Body{Body: bytes.NewReader(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: pvecloudhook_service.HeaderEvent, Value: event},
		ut.Header{Key: pvecloudhook_service.HeaderTimestamp, Value: tsStr},
		ut.Header{Key: pvecloudhook_service.HeaderSign, Value: pvecloudhook_service.Sign(secret, tsStr, body)},
		ut.Header{Key: pvecloudhook_service.HeaderDelivery, Value: delivery},
	)
	resp := w.Result()
	var out map[string]any
	_ = sonic.Unmarshal(resp.Body(), &out)
	return resp.StatusCode(), out
}

func TestWebhookSignatureAndEvents(t *testing.T) {
	fx := setupHookFixture(t)
	defer fx.cleanup()
	pvecloudhook_service.ResetDedupe()
	ctx := context.Background()
	pool := globals.DB.Pool
	r := hookEngine()
	now := time.Now().Unix()
	uniq := strconv.FormatInt(time.Now().UnixNano(), 10)
	base := map[string]any{"instanceId": fx.externalID, "name": "INS-X", "tenantId": "t-1", "vmid": 105, "node": "node-uuid"}

	// 坏签名 → 401
	if status, _ := deliver(r, "wrong-secret", "instance.ready", uniq+"-bad", now, base); status != 401 {
		t.Fatalf("bad signature: status %d", status)
	}
	// 过期时间戳 → 401
	if status, _ := deliver(r, fx.secret, "instance.ready", uniq+"-old", now-3600, base); status != 401 {
		t.Fatalf("stale timestamp: status %d", status)
	}

	// ready → active + main_ip + 日志
	payload := map[string]any{}
	for k, v := range base {
		payload[k] = v
	}
	payload["status"] = "running"
	payload["billingState"] = "active"
	payload["publicIp"] = "203.0.113.20"
	status, out := deliver(r, fx.secret, "instance.ready", uniq+"-ready", now, payload)
	if status != 200 || out["ok"] != true || out["matched"] != true {
		t.Fatalf("ready: status %d body %v", status, out)
	}
	var provStatus, mainIP, power string
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT provision_status, main_ip, power_status, raw::text FROM service_instance_hosts WHERE service_instance_id = $1`,
		fx.instanceID).Scan(&provStatus, &mainIP, &power, &raw); err != nil {
		t.Fatal(err)
	}
	if provStatus != "active" || mainIP != "203.0.113.20" || power != "on" {
		t.Fatalf("host after ready: status=%s ip=%s power=%s", provStatus, mainIP, power)
	}
	var rawMap map[string]any
	_ = sonic.Unmarshal(raw, &rawMap)
	if rawMap["taskid"] != "task-1" || rawMap["billing_state"] != "active" || rawMap["vmid"] != float64(105) {
		t.Fatalf("raw 应合并而不是覆盖: %s", raw)
	}
	var logs int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1 AND action = 'webhook:instance.ready' AND actor_type = 'system'`, fx.instanceID).Scan(&logs)
	if logs != 1 {
		t.Fatalf("应落一条操作日志, got %d", logs)
	}

	// 同一 delivery 重放 → 去重、不重复记日志
	if status, out := deliver(r, fx.secret, "instance.ready", uniq+"-ready", now, payload); status != 200 || out["duplicate"] != true {
		t.Fatalf("duplicate: status %d body %v", status, out)
	}
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1`, fx.instanceID).Scan(&logs)
	if logs != 1 {
		t.Fatalf("重放不应再记日志, got %d", logs)
	}

	// suspended → power off + billing_state
	payload["billingState"] = "suspended"
	if status, _ := deliver(r, fx.secret, "instance.suspended", uniq+"-susp", now, payload); status != 200 {
		t.Fatalf("suspended: %d", status)
	}
	_ = pool.QueryRow(ctx, `SELECT power_status, raw::text FROM service_instance_hosts WHERE service_instance_id = $1`, fx.instanceID).Scan(&power, &raw)
	_ = sonic.Unmarshal(raw, &rawMap)
	if power != "off" || rawMap["billing_state"] != "suspended" {
		t.Fatalf("after suspended: power=%s raw=%s", power, raw)
	}

	// failed → provision_status failed + 错误原话
	failed := map[string]any{"instanceId": fx.externalID, "status": "error", "error": "no space left on device"}
	if status, _ := deliver(r, fx.secret, "instance.failed", uniq+"-fail", now, failed); status != 200 {
		t.Fatalf("failed: %d", status)
	}
	var provErr string
	_ = pool.QueryRow(ctx, `SELECT provision_status, provision_error FROM service_instance_hosts WHERE service_instance_id = $1`, fx.instanceID).Scan(&provStatus, &provErr)
	if provStatus != "failed" || provErr != "no space left on device" {
		t.Fatalf("after failed: %s %q", provStatus, provErr)
	}
	var failLogs int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1 AND action = 'webhook:instance.failed' AND result = 'fail'`, fx.instanceID).Scan(&failLogs)
	if failLogs != 1 {
		t.Fatalf("failed 事件应记为 fail 日志, got %d", failLogs)
	}

	// 未知实例 → 200 但 matched=false（pve-cloud 不该重试）
	if status, out := deliver(r, fx.secret, "instance.deleted", uniq+"-unk", now, map[string]any{"instanceId": "nope-" + uniq}); status != 200 || out["matched"] != false {
		t.Fatalf("unknown instance: %d %v", status, out)
	}
	// ping（订阅测试）→ 200
	if status, out := deliver(r, fx.secret, "ping", uniq+"-ping", now, map[string]any{"event": "ping"}); status != 200 || out["note"] != "pong" {
		t.Fatalf("ping: %d %v", status, out)
	}
}
