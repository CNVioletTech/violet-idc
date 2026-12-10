package tenant_service

// 后台手工设置实名状态（2.6.0.0，两版都有）：校验、同一事务里写状态 + 变更记录 + 操作日志、
// 变更记录查询、通用更新接口收口。需要真实 PostgreSQL（APP_DATABASE_URL），连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestCheckRealNameStatusInput(t *testing.T) {
	cases := []struct {
		status int32
		reason string
		want   int
	}{
		{1, "线下核对过证件", code.TenantSuccess},
		{0, "  撤销  ", code.TenantSuccess},
		{2, "审核中不能手工设", code.TenantRealNameStatusInvalid},
		{3, "x", code.TenantRealNameStatusInvalid},
		{-1, "x", code.TenantRealNameStatusInvalid},
		{1, "", code.TenantRealNameReasonRequired},
		{1, "   \n ", code.TenantRealNameReasonRequired},
		{1, strings.Repeat("字", RealNameReasonMaxRunes), code.TenantSuccess},
		{1, strings.Repeat("字", RealNameReasonMaxRunes+1), code.TenantRealNameReasonTooLong},
	}
	for _, c := range cases {
		if _, got := CheckRealNameStatusInput(c.status, c.reason); got != c.want {
			t.Errorf("status=%d reason=%q：得到 %d，想要 %d", c.status, c.reason, got, c.want)
		}
	}
	if r, _ := CheckRealNameStatusInput(0, "  撤销  "); r != "撤销" {
		t.Errorf("原因应去掉首尾空白，得到 %q", r)
	}
}

// mkRealNameTenant 建一个测试租户（带用户），测试结束删掉连同它的日志。
func mkRealNameTenant(t *testing.T, status int16) int64 {
	t.Helper()
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	var uid, tid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "rns-"+sfx).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, real_name_status) VALUES ($1, $2, $3) RETURNING id`,
		uid, "实名测试-"+sfx, status).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM tenant_messages WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(bg, `DELETE FROM notification_logs WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(bg, `DELETE FROM tenant_real_name_logs WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(bg, `DELETE FROM operation_records WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(bg, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, uid)
	})
	return tid
}

func testAdminID(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(context.Background(), `SELECT id FROM admins ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		t.Skipf("skip: 库里没有管理员（先 seed）: %v", err)
	}
	return id
}

func TestSetRealNameStatus(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	adminID := testAdminID(t)
	actor := RealNameActor{AdminId: adminID, AdminName: "tester", Ip: "127.0.0.1",
		Url: "/api/v1/admin/tenants/1/real-name-status", Method: "POST", UserAgent: "go-test"}
	tid := mkRealNameTenant(t, realNameReview)

	// 审核中 → 已实名
	res, ret := SetRealNameStatus(ctx, tid, 1, "  线下核对过营业执照原件 ", actor)
	if ret != code.TenantSuccess || res == nil {
		t.Fatalf("设置失败: %d", ret)
	}
	if res.FromStatus != realNameReview || res.ToStatus != realNameVerified || res.LogId <= 0 || res.TenantId != tid {
		t.Fatalf("结果不对: %+v", res)
	}
	var st int16
	if err := pool.QueryRow(ctx, `SELECT real_name_status FROM tenants WHERE id = $1`, tid).Scan(&st); err != nil || st != realNameVerified {
		t.Fatalf("租户状态应为 1，得到 %d (%v)", st, err)
	}
	// 变更记录
	var from, to int16
	var reason, admName, src string
	var admID int64
	if err := pool.QueryRow(ctx, `SELECT from_status, to_status, reason, admin_id, admin_name, source FROM tenant_real_name_logs WHERE id = $1`,
		res.LogId).Scan(&from, &to, &reason, &admID, &admName, &src); err != nil {
		t.Fatal(err)
	}
	if from != 2 || to != 1 || reason != "线下核对过营业执照原件" || admID != adminID || admName != "tester" || src != "admin_set" {
		t.Fatalf("变更记录不对: %d→%d %q %d %q %q", from, to, reason, admID, admName, src)
	}
	// 操作日志：module=realname、tenant_id=该租户（客户日志里看得到），描述里有前后状态和原因
	var desc, params string
	if err := pool.QueryRow(ctx, `SELECT description, params FROM operation_records WHERE tenant_id = $1 AND module = 'realname' ORDER BY id DESC LIMIT 1`,
		tid).Scan(&desc, &params); err != nil {
		t.Fatalf("没写操作日志: %v", err)
	}
	if !strings.Contains(desc, "审核中 → 已实名") || !strings.Contains(desc, "线下核对过营业执照原件") {
		t.Fatalf("操作日志描述不对: %q", desc)
	}
	if !strings.Contains(params, `"from_status":2`) || !strings.Contains(params, `"to_status":1`) {
		t.Fatalf("操作日志参数不对: %q", params)
	}

	// 状态没变
	if _, ret := SetRealNameStatus(ctx, tid, 1, "再设一次", actor); ret != code.TenantRealNameStatusUnchanged {
		t.Fatalf("状态没变应回 60055，得到 %d", ret)
	}
	// 已实名 → 未实名
	res2, ret := SetRealNameStatus(ctx, tid, 0, "证件过期，撤销", actor)
	if ret != code.TenantSuccess || res2.FromStatus != 1 || res2.ToStatus != 0 {
		t.Fatalf("撤销失败: %d %+v", ret, res2)
	}
	// 校验 / 不存在 / 没有操作员
	if _, ret := SetRealNameStatus(ctx, tid, 1, "", actor); ret != code.TenantRealNameReasonRequired {
		t.Errorf("没填原因应回 60054，得到 %d", ret)
	}
	if _, ret := SetRealNameStatus(ctx, tid, 2, "x", actor); ret != code.TenantRealNameStatusInvalid {
		t.Errorf("设成审核中应回 60053，得到 %d", ret)
	}
	if _, ret := SetRealNameStatus(ctx, 0, 1, "x", actor); ret != code.TenantNotFound {
		t.Errorf("租户 0 应回 60014，得到 %d", ret)
	}
	if _, ret := SetRealNameStatus(ctx, tid+1_000_000_000, 1, "x", actor); ret != code.TenantNotFound {
		t.Errorf("不存在的租户应回 60014，得到 %d", ret)
	}
	if _, ret := SetRealNameStatus(ctx, tid, 1, "x", RealNameActor{}); ret != code.TenantRealNameStatusSetFailed {
		t.Errorf("没有操作员应拒绝（60057），得到 %d", ret)
	}
	if err := pool.QueryRow(ctx, `SELECT real_name_status FROM tenants WHERE id = $1`, tid).Scan(&st); err != nil || st != realNameUnverified {
		t.Fatalf("被拒绝的请求不该改状态，应仍为 0，得到 %d", st)
	}

	// 变更记录：倒序、两条
	list, total, ret := ListRealNameLogs(ctx, tid, 1, 20)
	if ret != code.TenantSuccess || total != 2 || len(list) != 2 {
		t.Fatalf("变更记录应有 2 条: ret=%d total=%d len=%d", ret, total, len(list))
	}
	if list[0].ToStatus != 0 || list[1].ToStatus != 1 || list[0].CreatedAt == "" || list[0].AdminName != "tester" {
		t.Fatalf("变更记录顺序 / 字段不对: %+v", list)
	}
	if l, n, _ := ListRealNameLogs(ctx, tid, 2, 1); n != 2 || len(l) != 1 || l[0].ToStatus != 1 {
		t.Fatalf("分页不对: n=%d %+v", n, l)
	}
	if _, _, ret := ListRealNameLogs(ctx, tid+1_000_000_000, 1, 20); ret != code.TenantNotFound {
		t.Errorf("不存在的租户应回 60014，得到 %d", ret)
	}
}

// 2.6.0.0 跟进 #10：手工设置实名状态成功后给客户发一条通知（事件 realname.status_set，站内信一定落；
// 邮件 / 短信按发送设置和模板）。只说状态变成了什么、有疑问联系客服，不带管理员填的原因（那是内部备注）。
// 状态没变、校验没过的不发。
func TestSetRealNameStatusNotifiesCustomer(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	actor := RealNameActor{AdminId: testAdminID(t), AdminName: "tester", Ip: "127.0.0.1",
		Url: "/api/v1/admin/tenants/1/real-name-status", Method: "POST", UserAgent: "go-test"}
	tid := mkRealNameTenant(t, realNameReview)
	const reason = "内部备注：电话核对过营业执照原件"

	type msg struct{ title, content string }
	msgs := func() []msg {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT title, content FROM tenant_messages
			WHERE tenant_id = $1 AND event = 'realname.status_set' ORDER BY id`, tid)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []msg
		for rows.Next() {
			var m msg
			if err := rows.Scan(&m.title, &m.content); err != nil {
				t.Fatal(err)
			}
			out = append(out, m)
		}
		return out
	}
	noReason := func(m msg) {
		t.Helper()
		for _, s := range []string{m.title, m.content} {
			if strings.Contains(s, "电话核对") || strings.Contains(s, "内部备注") {
				t.Fatalf("通知里不该带管理员填的原因: %q", s)
			}
		}
	}

	// 审核中 → 已实名：一条
	if _, ret := SetRealNameStatus(ctx, tid, 1, reason, actor); ret != code.TenantSuccess {
		t.Fatalf("设置失败: %d", ret)
	}
	got := msgs()
	if len(got) != 1 {
		t.Fatalf("设成已实名后应给客户发 1 条站内信，得到 %d 条", len(got))
	}
	if !strings.Contains(got[0].title, "已实名") || !strings.Contains(got[0].content, "已实名") {
		t.Fatalf("通知里要写明新状态「已实名」: %+v", got[0])
	}
	if !strings.Contains(got[0].content, "客服") {
		t.Fatalf("通知里要告诉客户有疑问联系客服: %q", got[0].content)
	}
	noReason(got[0])
	var logs int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM notification_logs WHERE tenant_id = $1 AND event = 'realname.status_set'`,
		tid).Scan(&logs); err != nil || logs == 0 {
		t.Fatalf("外发渠道应留发送记录（没启用渠道时是「跳过」），得到 %d 条 (%v)", logs, err)
	}

	// 状态没变、没填原因：都不发
	if _, ret := SetRealNameStatus(ctx, tid, 1, "再设一次", actor); ret != code.TenantRealNameStatusUnchanged {
		t.Fatalf("状态没变应回 60055，得到 %d", ret)
	}
	if _, ret := SetRealNameStatus(ctx, tid, 0, "  ", actor); ret != code.TenantRealNameReasonRequired {
		t.Fatalf("没填原因应回 60054，得到 %d", ret)
	}
	if n := len(msgs()); n != 1 {
		t.Fatalf("没设成功不该发通知，现在有 %d 条", n)
	}

	// 已实名 → 未实名：第二条
	if _, ret := SetRealNameStatus(ctx, tid, 0, reason, actor); ret != code.TenantSuccess {
		t.Fatalf("撤销失败: %d", ret)
	}
	got = msgs()
	if len(got) != 2 {
		t.Fatalf("设成未实名后应共有 2 条站内信，得到 %d 条", len(got))
	}
	if !strings.Contains(got[1].title, "未实名") || !strings.Contains(got[1].content, "未实名") {
		t.Fatalf("通知里要写明新状态「未实名」: %+v", got[1])
	}
	noReason(got[1])
}

// 通用更新接口：实名状态和当前一样就忽略、其余照存；不一样整个拒绝、什么都不存。
func TestAdminUpdateTenantRealNameGuard(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	tid := mkRealNameTenant(t, realNameUnverified)
	svc := Get()

	name := "改名-带相同实名状态"
	same := int32(0)
	if _, ret := svc.AdminUpdateTenant(ctx, nil, &tenant.AdminUpdateTenantReq{Id: tid, Name: &name, RealNameStatus: &same}); ret != code.TenantSuccess {
		t.Fatalf("实名状态没变应照常保存，得到 %d", ret)
	}
	var got string
	var st int16
	if err := pool.QueryRow(ctx, `SELECT name, real_name_status FROM tenants WHERE id = $1`, tid).Scan(&got, &st); err != nil || got != name || st != 0 {
		t.Fatalf("应改了名、状态不变: %q %d %v", got, st, err)
	}

	name2 := "改名-想顺便改实名"
	diff := int32(1)
	if _, ret := svc.AdminUpdateTenant(ctx, nil, &tenant.AdminUpdateTenantReq{Id: tid, Name: &name2, RealNameStatus: &diff}); ret != code.TenantRealNameStatusUseDedicated {
		t.Fatalf("通用接口改实名状态应回 60056，得到 %d", ret)
	}
	if err := pool.QueryRow(ctx, `SELECT name, real_name_status FROM tenants WHERE id = $1`, tid).Scan(&got, &st); err != nil || got != name || st != 0 {
		t.Fatalf("被拒绝时什么都不该存: %q %d %v", got, st, err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_real_name_logs WHERE tenant_id = $1`, tid).Scan(&n)
	if n != 0 {
		t.Fatalf("通用接口不该写变更记录，得到 %d 条", n)
	}
}
