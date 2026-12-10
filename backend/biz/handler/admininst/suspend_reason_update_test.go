package admininst

// #100 第 6 项：暂停以后改「给客户看的说明」。
// PUT /api/v1/admin/service-instances/:id/suspend-reason {"customer_reason": "…"}：只在已暂停时可用；只改说明，不碰上游
// （不落开通任务）、不改状态、不动管理员内部备注；去首尾空白、最多 200 字（超了回 10003）、空串恢复默认文案；
// 权限和「暂停」同一个权限点（admin:service-instances::suspend:post）；走管理端实例运维组，记进实例操作日志。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/handler/vmops"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

const suspendReasonRoute = "/api/v1/admin/service-instances/:id/suspend-reason"

func TestUpdateSuspendReasonAuthority(t *testing.T) {
	got := middleware.CanonicalAuthority(middleware.PathToAuthority(suspendReasonRoute, "PUT"))
	if got != "admin:service-instances::suspend:post" {
		t.Fatalf("改暂停说明应和「暂停」同一个权限点 admin:service-instances::suspend:post，得到 %q", got)
	}
}

func TestUpdateSuspendReason(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	var steps []func()
	t.Cleanup(func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	})
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "fu_sr_u_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	tid := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'fu_sr', 1, 1) RETURNING id`, uid)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "fu_sr_c_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`, "fu_sr_rt_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "fu_sr_p_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	newInst := func(status int16, billing, extra string) int64 {
		t.Helper()
		sid := id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_status, admin_notes, extra, suspended_at)
			VALUES ($1, $2, 'x', '{}'::jsonb, $3::smallint, 'prepaid', $4, '管理员内部备注 NOTE-SECRET', $5::jsonb,
			        CASE WHEN $3::smallint = 2 THEN NOW() END) RETURNING id`, tid, pid, status, billing, extra)
		steps = append(steps, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1`, sid)
			_, _ = pool.Exec(ctx, `DELETE FROM provision_tasks WHERE service_instance_id = $1`, sid)
			_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid)
		})
		return sid
	}

	// 走管理端实例运维组同一套中间件：AdminOps 打标 + 实例操作日志，然后是 handler
	put := func(sid int64, body string) int {
		t.Helper()
		c := app.NewContext(0)
		c.SetFullPath(suspendReasonRoute)
		c.Request.Header.SetMethod("PUT")
		c.Params = param.Params{{Key: "id", Value: fmt.Sprint(sid)}}
		c.Request.SetBody([]byte(body))
		c.Set("admin_id", int64(7))
		c.SetHandlers(app.HandlersChain{vmops.AdminOps(), vmops.ActionLog(entity.ActorAdmin), UpdateSuspendReason})
		c.Next(ctx)
		var r struct {
			Code int `json:"code"`
		}
		_ = sonic.Unmarshal(c.Response.Body(), &r)
		return r.Code
	}
	type state struct {
		status  int16
		notes   string
		text    string
		hasText bool
		code    string
		tasks   int
		logs    int
		visible string
	}
	read := func(sid int64) state {
		t.Helper()
		var s state
		var billing string
		var extra map[string]any
		if err := pool.QueryRow(ctx, `SELECT status, COALESCE(admin_notes, ''), billing_status, COALESCE(extra, '{}'::jsonb),
		        COALESCE(extra->'suspension'->>'text', ''), COALESCE(extra->'suspension' ? 'text', false), COALESCE(extra->'suspension'->>'code', ''),
		        (SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1),
		        (SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1 AND action = 'suspend-reason.update')
		   FROM service_instances WHERE id = $1`, sid).Scan(&s.status, &s.notes, &billing, &extra, &s.text, &s.hasText, &s.code, &s.tasks, &s.logs); err != nil {
			t.Fatal(err)
		}
		s.visible = suspendreason.Text(s.status, billing, extra)
		return s
	}

	adminSus := fmt.Sprintf(`{"suspension": %s}`, suspendreason.JSON(suspendreason.CodeAdmin, "原来的说明"))
	si := newInst(2, "normal", adminSus)

	// 改说明：去首尾空白；状态、内部备注不变；不落开通任务（不碰上游）；记一条实例操作日志
	if rc := put(si, `{"customer_reason": "  机房网络割接，暂停到今晚 22 点  "}`); rc != code.Success {
		t.Fatalf("已暂停的实例改说明应成功，得到 %d", rc)
	}
	s := read(si)
	t.Logf("改完：%+v", s)
	if s.visible != "机房网络割接，暂停到今晚 22 点" || s.status != 2 || s.notes != "管理员内部备注 NOTE-SECRET" || s.code != suspendreason.CodeAdmin {
		t.Errorf("应只改说明（去首尾空白），状态、内部备注、原因分类不变，得到 %+v", s)
	}
	if s.tasks != 0 {
		t.Errorf("只改说明不该碰上游（落了 %d 条开通任务）", s.tasks)
	}
	if s.logs != 1 {
		t.Errorf("应记 1 条实例操作日志 suspend-reason.update，得到 %d", s.logs)
	}
	// 空串：恢复默认文案（按原因分类）
	if rc := put(si, `{"customer_reason": "   "}`); rc != code.Success {
		t.Fatalf("空串应成功，得到 %d", rc)
	}
	if s := read(si); s.hasText || s.visible != suspendreason.TextAdmin {
		t.Errorf("空串应去掉说明、恢复默认文案，得到 %+v", s)
	}

	// 超 200 字：10003，什么都不改
	long := strings.Repeat("长", suspendreason.MaxTextLen+1)
	if rc := put(si, `{"customer_reason": "`+long+`"}`); rc != code.InvalidRequest {
		t.Errorf("超过 200 字应回 10003，得到 %d", rc)
	}
	// 没带 customer_reason：10003（不当成恢复默认）
	if rc := put(si, `{}`); rc != code.InvalidRequest {
		t.Errorf("没带 customer_reason 应回 10003，得到 %d", rc)
	}
	if s := read(si); s.visible != suspendreason.TextAdmin {
		t.Errorf("被拒的请求不该改说明，得到 %+v", s)
	}

	// 没暂停的实例：60524，不改
	active := newInst(1, "normal", `{}`)
	if rc := put(active, `{"customer_reason": "不该写进去"}`); rc != code.ServiceInstanceNotSuspended {
		t.Errorf("没暂停的实例应回 60524，得到 %d", rc)
	}
	if s := read(active); s.text != "" || s.status != 1 {
		t.Errorf("没暂停的实例不该改，得到 %+v", s)
	}
	// 不存在的实例：60501
	if rc := put(active+1000000000, `{"customer_reason": "x"}`); rc != code.ServiceInstanceNotFound {
		t.Errorf("不存在的实例应回 60501，得到 %d", rc)
	}

	// 本功能上线前就暂停的老实例（没记原因、欠费暂停）：补一份记录，原因分类按欠费推断；再改回空串，客户看到欠费文案
	legacy := newInst(2, "grace_period", `{}`)
	if rc := put(legacy, `{"customer_reason": "请尽快付清账单"}`); rc != code.Success {
		t.Fatalf("老实例改说明 %d", rc)
	}
	if s := read(legacy); s.visible != "请尽快付清账单" || s.code != suspendreason.CodeOverdue {
		t.Errorf("老实例应补记录、按欠费推断分类，得到 %+v", s)
	}
	if rc := put(legacy, `{"customer_reason": ""}`); rc != code.Success {
		t.Fatalf("老实例恢复默认 %d", rc)
	}
	if s := read(legacy); s.visible != suspendreason.TextOverdue {
		t.Errorf("老实例恢复默认应是欠费文案，得到 %+v", s)
	}
}
