package admininst

// 用户端 GET /api/v1/service-instances/:id/logs 复用本包的 Logs。客户只能看到白名单字段：
//   - 管理员在客户实例上的操作：只写「平台管理员」，不给管理员用户名、来源 IP、请求参数（后台改配的 reason 只做审计用），
//     失败原因只给业务文案，不给渠道原话（里面有上游地址、内网 IP）；
//   - 只看当前主人名下的记录：实例过户以后（transfer_service 只改 service_instances.tenant_id），
//     新主人看不到原主人的用户名、IP 和操作。
// 管理端（AdminOps）照旧看整行。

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
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

func TestClientLogsHideAdminDetailsAndPrevOwner(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var uidA, tidA, uidB, tidB, cat, rt, pid, sid int64
	steps := []func(){}
	defer func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	}()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, fmt.Sprintf("cl_a_%d", ts)).Scan(&uidA))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uidA) })
	must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'cl_a', 1, 1) RETURNING id`, uidA).Scan(&tidA))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tidA) })
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, fmt.Sprintf("cl_b_%d", ts)).Scan(&uidB))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uidB) })
	must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'cl_b', 1, 1) RETURNING id`, uidB).Scan(&tidB))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tidB) })
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, fmt.Sprintf("cl_c_%d", ts)).Scan(&cat))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`, fmt.Sprintf("cl_rt_%d", ts)).Scan(&rt))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, rt, fmt.Sprintf("cl_p_%d", ts)).Scan(&pid))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tidA, pid).Scan(&sid))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid) })
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1`, sid) })

	// 写记录走 vmops.ActionLog 中间件落库的同一个入口（RecordAction），值是中间件在真实请求里会写的东西：
	// 管理端组 actorOf → 管理员名 + c.ClientIP()；params = 请求体；errMsg = 管理端响应的 message
	// （业务文案 +「：」+ 渠道原话，管理端的 TextFor 不清洗）。
	adminChange := func(tid int64) {
		service_instance_service.RecordAction(ctx, sid, tid,
			service_instance_service.LogActor{Type: entity.ActorAdmin, ID: 1, Name: "ops-zhang", IP: "198.51.100.7"},
			"change-specs", map[string]any{"specs": map[string]any{"cpu": 2}, "sync_remote": true, "reason": "内部：客户投诉多，先降配观察"},
			false, `操作执行失败：Post "http://10.0.0.5:8006/api2/json/nodes/pve-02/qemu/101/config": dial tcp 10.0.0.5:8006: connect: connection refused`,
			time.Second, 0)
	}
	// 原主人 A 名下：管理员一次、A 自己一次
	adminChange(tidA)
	service_instance_service.RecordAction(ctx, sid, tidA,
		service_instance_service.LogActor{Type: entity.ActorUser, ID: uidA, Name: "cl_a_owner", IP: "203.0.113.50"},
		"power.reboot", map[string]any{"action": "reboot"}, true, "", time.Second, 0)
	// 过户给 B（transfer_service/flow.go 只改这一列）
	if _, err := pool.Exec(ctx, `UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, sid, tidB); err != nil {
		t.Fatal(err)
	}
	// 过户以后：B 自己一次、管理员一次
	service_instance_service.RecordAction(ctx, sid, tidB,
		service_instance_service.LogActor{Type: entity.ActorUser, ID: uidB, Name: "cl_b_owner", IP: "192.0.2.9"},
		"power.start", map[string]any{"action": "start"}, true, "", time.Second, 0)
	adminChange(tidB)

	call := func(ctx context.Context, tid int64) (string, []map[string]any) {
		t.Helper()
		c := app.NewContext(0)
		c.Params = append(c.Params, param.Param{Key: "id", Value: fmt.Sprint(sid)})
		if tid > 0 {
			c.Set("tenant_id", tid)
		}
		Logs(ctx, c)
		body := string(c.Response.Body())
		var out struct {
			Code int `json:"code"`
			Data struct {
				List  []map[string]any `json:"list"`
				Count int64            `json:"count"`
			} `json:"data"`
		}
		if err := sonic.UnmarshalString(body, &out); err != nil || out.Code != code.Success {
			t.Fatalf("Logs 回包不对: %s", body)
		}
		return body, out.Data.List
	}

	body, list := call(ctx, tidB)
	t.Logf("客户 B 看到的 /logs：%s", body)
	for _, s := range []string{"198.51.100.7", "ops-zhang", "内部：客户投诉多", "10.0.0.5", "api2/json", "203.0.113.50", "cl_a_owner", "reason"} {
		if strings.Contains(body, s) {
			t.Errorf("用户端操作记录带出了 %q", s)
		}
	}
	if len(list) != 2 {
		t.Fatalf("B 只应看到过户以后自己名下的 2 条，得到 %d 条", len(list))
	}
	// 新的在前：管理员那条、B 自己那条
	adm, own := list[0], list[1]
	if adm["actor_type"] != entity.ActorAdmin || adm["actor_name"] != "平台管理员" || adm["ip"] != "" ||
		adm["action"] != "change-specs" || adm["result"] != "fail" || adm["error"] != "操作执行失败" {
		t.Errorf("管理员那条应只写平台管理员、不带 IP，失败原因只留业务文案: %v", adm)
	}
	if own["actor_name"] != "cl_b_owner" || own["ip"] != "192.0.2.9" || own["action"] != "power.start" || own["result"] != "ok" {
		t.Errorf("客户自己的操作照旧带名字和 IP: %v", own)
	}
	// 白名单：客户端控制台（新控制台 detail.vue、经典版 ActionLogTab.vue）用到的字段都在，别的不给
	allowed := map[string]bool{"id": true, "created_at": true, "action": true, "result": true, "error": true,
		"actor_type": true, "actor_id": true, "actor_name": true, "ip": true, "duration_ms": true}
	for _, need := range []string{"id", "created_at", "action", "result", "error", "actor_type", "actor_name", "ip", "duration_ms"} {
		if _, ok := own[need]; !ok {
			t.Errorf("客户端要用的字段 %s 没返回: %v", need, own)
		}
	}
	for _, row := range list {
		for k := range row {
			if !allowed[k] {
				t.Errorf("用户端操作记录多给了字段 %s: %v", k, row)
			}
		}
	}

	// 原主人 A 已经不是这台实例的主人了：查不到
	c := app.NewContext(0)
	c.Params = append(c.Params, param.Param{Key: "id", Value: fmt.Sprint(sid)})
	c.Set("tenant_id", tidA)
	Logs(ctx, c)
	if strings.Contains(string(c.Response.Body()), "cl_a_owner") || strings.Contains(string(c.Response.Body()), "\"list\"") {
		t.Errorf("原主人过户后不应再能读这台实例的操作记录: %s", c.Response.Body())
	}

	// 管理端照旧看整行（4 条，含管理员名、IP、参数、渠道原话）
	body, list = call(service_instance_service.WithAdminOps(ctx), 0)
	if len(list) != 4 {
		t.Fatalf("管理端应看到全部 4 条，得到 %d", len(list))
	}
	for _, s := range []string{"198.51.100.7", "ops-zhang", "内部：客户投诉多", "10.0.0.5", "cl_a_owner"} {
		if !strings.Contains(body, s) {
			t.Errorf("管理端操作记录应带 %q: %s", s, body)
		}
	}
}
