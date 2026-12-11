package activity_service

// 跨实例操作记录（客户控制台「操作记录」页，实例详情里「查看全部」也跳到这里）和实例详情的 /logs 同一口径：
// 管理员在客户实例上的操作不给请求参数（后台改配的 reason 只做审计用）、不给渠道原话（上游地址、内网 IP），
// 上游回调记下的原话也去掉地址和 IP。客户自己的操作照旧带参数。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
)

func TestActivityListHidesAdminParamsAndChannelText(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var uid, tid, cat, rt, pid, sid int64
	var undo []func()
	defer func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, fmt.Sprintf("actadm_%d", ts)).Scan(&uid))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'actadm', 1, 1) RETURNING id`, uid).Scan(&tid))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, fmt.Sprintf("actadm_c_%d", ts)).Scan(&cat))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`, fmt.Sprintf("actadm_rt_%d", ts)).Scan(&rt))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, rt, fmt.Sprintf("actadm_p_%d", ts)).Scan(&pid))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tid, pid).Scan(&sid))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid) })
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1`, sid) })

	// 和 vmops.ActionLog 中间件、pvecloud 回调落库同一个入口
	service_instance_service.RecordAction(ctx, sid, tid,
		service_instance_service.LogActor{Type: entity.ActorAdmin, ID: 1, Name: "ops-zhang", IP: "198.51.100.7"},
		"change-specs", map[string]any{"specs": map[string]any{"cpu": 2}, "reason": "内部：客户投诉多，先降配观察"},
		false, `操作执行失败：Post "http://10.0.0.5:8006/api2/json/nodes/pve-02/qemu/101/config": dial tcp 10.0.0.5:8006: connect: connection refused`,
		time.Second, 0)
	service_instance_service.RecordAction(ctx, sid, tid,
		service_instance_service.LogActor{Type: entity.ActorSystem, Name: "pvecloud-webhook"},
		"webhook:instance.failed", map[string]any{"status": "failed", "reason": "qmp socket /var/run/qemu-server/101.qmp on node pve-02 timeout"}, false,
		`create vm failed: Post "https://10.1.2.3:8006/api2/json/nodes/n1/qemu": timeout`, 0, 0)
	service_instance_service.RecordAction(ctx, sid, tid,
		service_instance_service.LogActor{Type: entity.ActorUser, ID: uid, Name: "actadm_owner", IP: "203.0.113.50"},
		"power.reboot", map[string]any{"action": "reboot"}, true, "", time.Second, 0)

	list, total, ret := List(ctx, Query{TenantID: tid, InstanceID: sid})
	if ret != code.Success || total != 3 {
		t.Fatalf("ret=%d total=%d", ret, total)
	}
	raw, _ := sonic.MarshalString(list)
	t.Logf("客户看到的操作记录：%s", raw)
	for _, s := range []string{"198.51.100.7", "ops-zhang", "内部：客户投诉多", "reason", "10.0.0.5", "10.1.2.3", "api2/json", "pve-02"} {
		if strings.Contains(raw, s) {
			t.Errorf("客户的操作记录带出了 %q", s)
		}
	}
	for _, it := range list {
		switch it.Actor.Type {
		case entity.ActorAdmin:
			if len(it.Params) != 0 || it.Error != "操作执行失败" {
				t.Errorf("管理员的操作不给参数，失败原因只留业务文案: %+v", it)
			}
		case entity.ActorUser:
			if it.Params["action"] != "reboot" || it.Ip != "203.0.113.50" {
				t.Errorf("客户自己的操作照旧带参数和 IP: %+v", it)
			}
		case entity.ActorSystem:
			if _, ok := it.Params["reason"]; ok || it.Params["status"] != "failed" {
				t.Errorf("系统 / 上游回调的操作参数只给白名单（不给上游原话 reason），status 照给: %+v", it.Params)
			}
		}
	}
}
