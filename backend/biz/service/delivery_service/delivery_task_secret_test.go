package delivery_service

// 安全检查第 1 条：生命周期同步的新入口（EnqueueRemote / SyncRemote）落任务时没有像原来的 EnqueueTask 那样先过
// protectAccessInfo，变配任务把实例规格里客户下单时填的系统密码明文写进 provision_tasks.request，任务详情接口原样返回。
// 现在：落库前一律保护（有加密器时存成 <键>_enc 密文、没有就不存），任务详情返回前再去掉一次密码类的键（双保险）。
// 两个版本都跑。

import (
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
)

func TestLifecycleTaskRequestHasNoPassword(t *testing.T) {
	f := setup(t)
	enableFake(t, f, rvProbeName)
	const pw, nested = "PW-plain-9f3k2", "NESTED-PW-7h1x"

	crt := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'pw', $2) RETURNING id`, "dlv-pw"+f.sfx, rvProbeName)
	cat := f.id(`INSERT INTO product_categories (name, code) VALUES ('dlv-pw', $1) RETURNING id`, "dlv-pw-cat"+f.sfx)
	pid := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, '密码测试', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "dlv-pw-p"+f.sfx)
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "dlv-pw-u"+f.sfx)
	tid := f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'dlv-pw') RETURNING id`, uid)
	si := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type, status, extra)
		VALUES ($1, $2, 'SI-pw', $3::jsonb, 'prepaid', 1, '{}'::jsonb) RETURNING id`, tid, pid,
		fmt.Sprintf(`{"cpu": 2, "root_password": %q, "login": {"password": %q, "user": "root"}}`, pw, nested))
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id = %d`, crt),
		fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat), fmt.Sprintf(`DELETE FROM products WHERE id = %d`, pid),
		fmt.Sprintf(`DELETE FROM users WHERE id = %d`, uid), fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tid),
		fmt.Sprintf(`DELETE FROM service_instances WHERE id = %d`, si),
		fmt.Sprintf(`DELETE FROM service_instance_hosts WHERE service_instance_id = %d`, si),
		fmt.Sprintf(`DELETE FROM provision_task_reviews WHERE task_id IN (SELECT id FROM provision_tasks WHERE tenant_id = %d)`, tid),
		fmt.Sprintf(`DELETE FROM provision_tasks WHERE tenant_id = %d`, tid))
	f.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, 'ext-pw', 'active')`, si, rvProbeName)
	inst := func() *entity.ServiceInstance { return repo.NewServiceInstanceRepo().FindByID(f.ctx, si) }
	// 第二台：上面没有在办的任务，当场做的变配会先落「执行中」占位
	si2 := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, billing_type, status, extra)
		VALUES ($1, $2, 'SI-pw2', $3::jsonb, 'prepaid', 1, '{}'::jsonb) RETURNING id`, tid, pid,
		fmt.Sprintf(`{"cpu": 2, "root_password": %q}`, pw))
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM service_instances WHERE id = %d`, si2),
		fmt.Sprintf(`DELETE FROM service_instance_hosts WHERE service_instance_id = %d`, si2))
	f.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, 'ext-pw2', 'active')`, si2, rvProbeName)

	noSecret := func(what string, id int64) {
		t.Helper()
		var raw string
		if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(request::text, '') FROM provision_tasks WHERE id = $1`, id).Scan(&raw); err != nil {
			t.Fatalf("%s：读任务 #%d: %v", what, id, err)
		}
		if strings.Contains(raw, pw) || strings.Contains(raw, nested) {
			t.Fatalf("%s：任务 #%d 的 request 里有明文密码: %s", what, id, raw)
		}
		d, fl := GetTask(f.ctx, id)
		if fl != nil {
			t.Fatalf("%s：任务详情 #%d: %v", what, id, fl)
		}
		out, _ := sonic.MarshalString(map[string]any{"request": d.Request, "result": d.Result})
		if strings.Contains(out, pw) || strings.Contains(out, nested) || strings.Contains(strings.ToLower(out), "password") {
			t.Fatalf("%s：任务详情 #%d 返回里还有密码（明文或密文键）: %s", what, id, out)
		}
	}

	// 1. 管理员改配置并同步上游：排队的变配任务（insertTaskTx）
	id, ret := service_instance_service.AdminChangeSpecs(f.ctx, inst(), map[string]any{"cpu": 4}, true,
		service_instance_service.TaskActor{Type: entity.ActorAdmin, ID: 1})
	if id <= 0 {
		t.Fatalf("改配置并同步上游应落任务，得到 id=%d code=%d", id, ret)
	}
	noSecret("改配置并同步上游", id)
	var specs map[string]any
	var raw string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT request->'specs' FROM provision_tasks WHERE id = $1`, id).Scan(&raw)
	_ = sonic.UnmarshalString(raw, &specs)
	if specs["cpu"] == nil {
		t.Fatalf("变配任务的规格本身要留着（只去掉密码），得到 %s", raw)
	}

	// 2. 当场做的变配：先落「执行中」占位（insertInlinePlaceholderTx），当场成功后占位记成功
	out := service_instance_service.SyncRemote(f.ctx, repo.NewServiceInstanceRepo().FindByID(f.ctx, si2), service_instance_service.SyncRequest{
		Verb: service_instance_service.VerbChangePlan, Trigger: service_instance_service.TriggerAdminSpecs,
		Specs: map[string]any{"cpu": 8, "root_password": pw}})
	var ph int64
	var inline string
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(MAX(id), 0) FROM provision_tasks WHERE service_instance_id = $1 AND verb = $2`,
		si2, entity.TaskVerbChangePlan).Scan(&ph)
	if ph == 0 {
		t.Fatalf("当场做的变配应落占位任务（结果 %+v）", out)
	}
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COALESCE(result->>'inline', '') FROM provision_tasks WHERE id = $1`, ph).Scan(&inline)
	if inline != "true" {
		t.Fatalf("第二台的变配应是当场做的占位任务，result.inline=%q（结果 %+v）", inline, out)
	}
	noSecret("当场变配的占位任务", ph)

	// 3. 其他几类（暂停、解除暂停、退订、续费同步）：请求里本来就没有规格，确认没有带出密码
	for _, verb := range []string{service_instance_service.VerbSuspend, service_instance_service.VerbUnsuspend,
		service_instance_service.VerbRenew, service_instance_service.VerbTerminate} {
		tid2, err := service_instance_service.EnqueueRemote(f.ctx, inst(), service_instance_service.SyncRequest{
			Verb: verb, Trigger: service_instance_service.TriggerAdmin, Reason: "测试", BillingCycle: "monthly", Periods: 1})
		if err != nil || tid2 <= 0 {
			continue // 同一台机器上排队规则可能把它并进已有任务；能落下来的都核对
		}
		noSecret("排队的"+verb, tid2)
	}

	// 4. 双保险：库里已经有明文的老行（比如修之前落下的），任务详情返回前也要去掉
	old := f.id(`INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		next_run_at, request, result, actor_type, actor_id, created_at, updated_at)
		VALUES ($1, 0, $2, 'changeplan', 'failed', 3, 3, NOW(), $3::jsonb, '{"access": {"password": "x"}}'::jsonb, 'system', 0, NOW(), NOW())
		RETURNING id`, si, tid, fmt.Sprintf(`{"specs": {"cpu": 2, "root_password": %q, "login": {"password": %q}}}`, pw, nested))
	d, fl := GetTask(f.ctx, old)
	if fl != nil {
		t.Fatal(fl)
	}
	got, _ := sonic.MarshalString(map[string]any{"request": d.Request, "result": d.Result})
	if strings.Contains(got, pw) || strings.Contains(got, nested) || strings.Contains(strings.ToLower(got), "password") {
		t.Fatalf("任务详情返回前应去掉密码类的键，得到 %s", got)
	}
	if !strings.Contains(got, `"cpu"`) {
		t.Fatalf("非密码项要留着，得到 %s", got)
	}
}
