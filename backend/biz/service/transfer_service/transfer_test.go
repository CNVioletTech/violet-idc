package transfer_service

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestMask(t *testing.T) {
	cases := map[string]string{
		"alice@example.com": "a***@example.com",
		"13800138000":       "138****8000",
		"alice":             "a***e",
		"ab":                "a*",
		"张三丰":               "张***丰",
	}
	for in, want := range cases {
		if got := maskIdentifier(in); got != want {
			t.Fatalf("mask %q = %q, want %q", in, got, want)
		}
	}
}

func TestTransferAcceptFlow(t *testing.T) {
	fx := setupTR(t)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	si := fx.inst("")
	// A 名下这台实例一张未付的续费账单（只含这台）→ 生效时作废；另一张已付的不动
	unpaid := fx.invoice(0, "0", si)
	paid := fx.invoice(1, "59.90", si)

	// 按邮箱（大小写不敏感）定位 B
	v, ret, reasons := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: strings.ToUpper(fx.bEmail), Remark: "公司内部调整"})
	if ret != code.Success {
		t.Fatalf("create: %d %v", ret, reasons)
	}
	if v.Status != entity.TransferStatusPending || v.Direction != "outgoing" || !v.Actions.Cancel || v.FromName != "" {
		t.Fatalf("outgoing view wrong: %+v", v)
	}
	if strings.Contains(v.TargetHint, fx.bEmail[2:8]) {
		t.Fatalf("target hint must be masked: %q", v.TargetHint)
	}

	// B 的「待我接受」：能看到续费价、到期时间（实时）、发起方名称打码，看不到 B 自己的信息
	in, total, _ := ListIncoming(ctx, fx.actorB(), ListQuery{Status: entity.TransferStatusPending})
	if total != 1 || len(in) != 1 {
		t.Fatalf("incoming list: %d", total)
	}
	iv := in[0]
	if !iv.Actions.Accept || !iv.Actions.Reject || iv.Actions.Cancel || iv.TargetHint != "" {
		t.Fatalf("incoming actions wrong: %+v", iv)
	}
	if !iv.Instance.Live || iv.Instance.RenewalPrice != "59.90" || iv.Instance.ExpiresAt == "" || iv.Instance.BillingCycle != "monthly" {
		t.Fatalf("incoming must show live renewal price & expiry: %+v", iv.Instance)
	}
	if iv.FromName == "" || strings.Contains(iv.FromName, "测试客户A") {
		t.Fatalf("from name must be masked: %q", iv.FromName)
	}
	// 第三方看不到
	if _, ret := Get(ctx, fx.actorC(), v.Id); ret != code.TransferNotFound {
		t.Fatalf("third party get: %d", ret)
	}
	if _, ret, _ := Accept(ctx, fx.actorC(), v.Id); ret != code.TransferNotFound {
		t.Fatalf("third party accept: %d", ret)
	}
	// 发起方不能自己接受；接收方不能撤回
	if _, ret, _ := Accept(ctx, fx.actorA(), v.Id); ret != code.TransferForbidden {
		t.Fatalf("sender accept: %d", ret)
	}
	if _, ret := Cancel(ctx, fx.actorB(), v.Id); ret != code.TransferForbidden {
		t.Fatalf("receiver cancel: %d", ret)
	}
	// 同一台不能重复发起
	if _, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bName}); ret != code.TransferPendingExists {
		t.Fatalf("duplicate pending: %d", ret)
	}

	// B 接受
	done, ret, reasons := Accept(ctx, fx.actorB(), v.Id)
	if ret != code.Success {
		t.Fatalf("accept: %d %v", ret, reasons)
	}
	if done.Status != entity.TransferStatusAccepted {
		t.Fatalf("status after accept: %s", done.Status)
	}
	var owner int64
	var autoRenew bool
	_ = pool.QueryRow(ctx, `SELECT tenant_id, auto_renew FROM service_instances WHERE id = $1`, si).Scan(&owner, &autoRenew)
	if owner != fx.tb || !autoRenew {
		t.Fatalf("instance must move to B with auto_renew kept: owner=%d auto=%v", owner, autoRenew)
	}
	var st1, st2 int16
	_ = pool.QueryRow(ctx, `SELECT status FROM invoices WHERE id = $1`, unpaid).Scan(&st1)
	_ = pool.QueryRow(ctx, `SELECT status FROM invoices WHERE id = $1`, paid).Scan(&st2)
	if st1 != 3 || st2 != 1 {
		t.Fatalf("unpaid invoice must be voided (3), paid untouched (1): %d %d", st1, st2)
	}
	// 操作记录：A 侧 transfer.create + transfer.out，B 侧 transfer.in；A 侧不留 B 的名字
	var aLogs, bLogs int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1 AND tenant_id = $2 AND action IN ('transfer.create','transfer.out')`, si, fx.ta).Scan(&aLogs)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1 AND tenant_id = $2 AND action = 'transfer.in'`, si, fx.tb).Scan(&bLogs)
	if aLogs != 2 || bLogs != 1 {
		t.Fatalf("action logs A=%d B=%d", aLogs, bLogs)
	}
	var leaked int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE tenant_id = $1 AND actor_name = 'ub'`, fx.ta).Scan(&leaked)
	if leaked != 0 {
		t.Fatal("receiver's name must not appear in sender's records")
	}
	// 生效后 A 再看：只剩快照，看不到 B 的实时数据
	ov, _ := Get(ctx, fx.actorA(), v.Id)
	if ov.Instance.Live || ov.Actions.Cancel || len(ov.VoidedInvoiceIds) != 1 {
		t.Fatalf("sender view after accept: %+v", ov)
	}
	// 已处理的不能再动
	if _, ret := Cancel(ctx, fx.actorA(), v.Id); ret != code.TransferStateInvalid {
		t.Fatalf("cancel after accept: %d", ret)
	}
	// 站内信：双方都收到（异步发送，稍等）
	deadline := time.Now().Add(3 * time.Second)
	for {
		var na, nb int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1 AND event LIKE 'instance.transfer_%'`, fx.ta).Scan(&na)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1 AND event LIKE 'instance.transfer_%'`, fx.tb).Scan(&nb)
		if na >= 2 && nb >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("site messages: A=%d B=%d (want >=2 each)", na, nb)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestTransferCancelRejectExpireAdmin(t *testing.T) {
	fx := setupTR(t)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool

	// 撤回：之后 B 接受不了
	si := fx.inst("")
	v, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bName})
	if ret != code.Success {
		t.Fatalf("create: %d", ret)
	}
	if c, ret := Cancel(ctx, fx.actorA(), v.Id); ret != code.Success || c.Status != entity.TransferStatusCancelled {
		t.Fatalf("cancel: %d", ret)
	}
	if _, ret, _ := Accept(ctx, fx.actorB(), v.Id); ret != code.TransferStateInvalid {
		t.Fatalf("accept after cancel: %d", ret)
	}

	// 拒绝：可以再次发起（部分唯一索引只管 pending）
	v2, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bPhone})
	if ret != code.Success {
		t.Fatalf("create by phone: %d", ret)
	}
	if r, ret := Reject(ctx, fx.actorB(), v2.Id); ret != code.Success || r.Status != entity.TransferStatusRejected {
		t.Fatalf("reject: %d", ret)
	}

	// 超时：接受时发现已过 72 小时 → 失效
	v3, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bName})
	if ret != code.Success {
		t.Fatalf("create 3: %d", ret)
	}
	_, _ = pool.Exec(ctx, `UPDATE instance_transfers SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, v3.Id)
	if _, ret, _ := Accept(ctx, fx.actorB(), v3.Id); ret != code.TransferExpired {
		t.Fatalf("accept expired: %d", ret)
	}
	var st string
	_ = pool.QueryRow(ctx, `SELECT status FROM instance_transfers WHERE id = $1`, v3.Id).Scan(&st)
	if st != entity.TransferStatusExpired {
		t.Fatalf("status after expired accept: %s", st)
	}

	// 定时扫描
	v4, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bName})
	if ret != code.Success {
		t.Fatalf("create 4: %d", ret)
	}
	_, _ = pool.Exec(ctx, `UPDATE instance_transfers SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, v4.Id)
	if n := SweepExpired(ctx); n < 1 {
		t.Fatalf("sweep: %d", n)
	}
	_ = pool.QueryRow(ctx, `SELECT status FROM instance_transfers WHERE id = $1`, v4.Id).Scan(&st)
	if st != entity.TransferStatusExpired {
		t.Fatalf("status after sweep: %s", st)
	}

	// 管理员强制取消
	v5, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bName})
	if ret != code.Success {
		t.Fatalf("create 5: %d", ret)
	}
	av, ret := AdminCancel(ctx, AdminActor{AdminID: 1, Name: "ops"}, v5.Id, "客户投诉")
	if ret != code.Success || av.Status != entity.TransferStatusAdminCancelled || av.HandleNote != "客户投诉" {
		t.Fatalf("admin cancel: %d %+v", ret, av)
	}
	if _, ret := AdminCancel(ctx, AdminActor{AdminID: 1}, v5.Id, ""); ret != code.TransferStateInvalid {
		t.Fatalf("admin cancel twice: %d", ret)
	}
	list, total := AdminList(ctx, AdminQuery{TenantID: fx.ta})
	if total != 5 || len(list) != 5 {
		t.Fatalf("admin list: %d", total)
	}

	// 发起后实例被管理员转走：接受时自动关单
	si2 := fx.inst("")
	v6, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si2, Target: fx.bName})
	if ret != code.Success {
		t.Fatalf("create 6: %d", ret)
	}
	_, _ = pool.Exec(ctx, `UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si2, fx.tc)
	if _, ret, _ := Accept(ctx, fx.actorB(), v6.Id); ret != code.TransferStateInvalid {
		t.Fatalf("accept after owner changed: %d", ret)
	}
	_ = pool.QueryRow(ctx, `SELECT status FROM instance_transfers WHERE id = $1`, v6.Id).Scan(&st)
	if st != entity.TransferStatusAdminCancelled {
		t.Fatalf("status after owner changed: %s", st)
	}

	// 实例始终在 A 名下
	var owner int64
	_ = pool.QueryRow(ctx, `SELECT tenant_id FROM service_instances WHERE id = $1`, si).Scan(&owner)
	if owner != fx.ta {
		t.Fatalf("instance must stay with A, got %d", owner)
	}
}

func TestTransferTargetAndActorRules(t *testing.T) {
	fx := setupTR(t)
	defer fx.cleanup()
	ctx := context.Background()
	si := fx.inst("")
	try := func(a Actor, target string, want int) {
		t.Helper()
		_, ret, _ := Create(ctx, a, CreateReq{ServiceInstanceID: si, Target: target})
		if ret != want {
			t.Fatalf("target %q by %d: want %d got %d", target, a.UserID, want, ret)
		}
	}
	try(fx.actorA(), "", code.TransferTargetRequired)
	try(fx.actorA(), "no_such_user_xyz", code.TransferTargetNotFound)
	try(fx.actorA(), "tr_t_a_"+itoa(fx.ts), code.TransferToSelf)
	try(fx.actorA(), "tr_t_mc_"+itoa(fx.ts), code.TransferTargetNotFound) // 别家的子账号
	try(fx.actorRA(), fx.bName, code.TransferForbidden)                   // 只读子账号不能发起
	// 别人的实例
	_, ret, _ := Create(ctx, fx.actorC(), CreateReq{ServiceInstanceID: si, Target: fx.bName})
	if ret != code.TransferInstanceNotFound {
		t.Fatalf("other tenant's instance: %d", ret)
	}
	if _, ret := Check(ctx, fx.actorC(), si); ret != code.TransferInstanceNotFound {
		t.Fatalf("check other tenant's instance: %d", ret)
	}
	// 对方账号被冻结 → 同样回"未找到"，不暴露状态
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE tenants SET status = 2 WHERE id = $1`, fx.tb)
	try(fx.actorA(), fx.bName, code.TransferTargetNotFound)
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE tenants SET status = 1 WHERE id = $1`, fx.tb)
	// 站点开关关掉
	_ = SetEnabled(ctx, false)
	try(fx.actorA(), fx.bName, code.TransferFeatureDisabled)
	_ = SetEnabled(ctx, true)
	try(fx.actorA(), fx.bName, code.Success)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// 每一种不能过户的情况都单独验一遍：发起时拒、Check 列出原因。
func TestTransferRejectionRules(t *testing.T) {
	fx := setupTR(t)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool

	cases := []struct {
		name  string
		setup func() int64
		want  int
	}{
		{"未开通", func() int64 { return fx.inst("status = 0") }, code.TransferInstanceNotActive},
		{"已暂停", func() int64 { return fx.inst("status = 2") }, code.TransferInstanceSuspended},
		{"已过期", func() int64 { return fx.inst("status = 3") }, code.TransferInstanceExpired},
		{"已退订", func() int64 { return fx.inst("status = 4") }, code.TransferInstanceTerminated},
		{"按量计费", func() int64 { return fx.inst("billing_type = 'postpaid'") }, code.TransferBillingTypeUnsupported},
		{"实例欠费", func() int64 { return fx.inst("billing_status = 'overdue'") }, code.TransferOverdue},
		{"宽限期", func() int64 { return fx.inst("billing_status = 'grace_period'") }, code.TransferOverdue},
		{"待生效降配", func() int64 { return fx.inst(`extra = '{"pending_specs":{"cpu":1}}'::jsonb`) }, code.TransferPendingDowngrade},
		{"未完成订单", func() int64 { si := fx.inst(""); fx.order(si, 0, ""); return si }, code.TransferUnpaidOrder},
		{"逾期账单", func() int64 { si := fx.inst(""); fx.invoice(2, "0", si); return si }, code.TransferOverdue},
		{"有在审的退款", func() int64 { si := fx.inst(""); fx.refund(fx.order(si, 1, ""), 0, "{}"); return si }, code.TransferRefundPending},
		{"合并账单", func() int64 { si := fx.inst(""); fx.invoice(0, "0", si, 0); return si }, code.TransferInvoiceUnsettled},
		{"部分支付账单", func() int64 { si := fx.inst(""); fx.invoice(0, "10.00", si); return si }, code.TransferInvoiceUnsettled},
		{"变配中", func() int64 {
			si := fx.inst("")
			_, _ = pool.Exec(ctx, `INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status) VALUES ($1, $2, 'changeplan', 'queued')`, si, fx.ta)
			return si
		}, code.TransferChanging},
		{"变配失败待重试", func() int64 {
			si := fx.inst("")
			_, _ = pool.Exec(ctx, `INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts) VALUES ($1, $2, 'changeplan', 'failed', 1, 5)`, si, fx.ta)
			return si
		}, code.TransferChanging},
		{"续费任务进行中", func() int64 {
			si := fx.inst("")
			_, _ = pool.Exec(ctx, `INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status) VALUES ($1, $2, 'renew', 'running')`, si, fx.ta)
			return si
		}, code.TransferTaskRunning},
		{"魔方对接进货", func() int64 {
			si := fx.inst("")
			fx.order(si, 1, `{"zjmf":{"downstream":{"downstream_host_id":"9"}}}`)
			return si
		}, code.TransferSupplyBound},
		{"代理商供货密钥进货", func() int64 { si := fx.inst(""); fx.order(si, 1, `{"api_key_id":987654321}`); return si }, code.TransferSupplyBound},
	}
	for _, c := range cases {
		si := c.setup()
		res, ret := Check(ctx, fx.actorA(), si)
		if ret != code.Success || res.Transferable || !hasCode(res.Reasons, c.want) {
			t.Fatalf("%s: check ret=%d %+v, want reason %d", c.name, ret, res, c.want)
		}
		_, ret, reasons := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: si, Target: fx.bName})
		if ret == code.Success || !hasCode(reasons, c.want) {
			t.Fatalf("%s: create ret=%d reasons=%v, want %d", c.name, ret, reasons, c.want)
		}
	}

	// 已付的普通订单不拦（只拦 status=0）
	ok := fx.inst("")
	fx.order(ok, 1, "")
	if res, _ := Check(ctx, fx.actorA(), ok); !res.Transferable {
		t.Fatalf("paid plain order must not block: %+v", res)
	}
	// 退完的、驳回的退款不拦；退「没算进订单」的那笔钱和机器没关系，也不拦
	fx.refund(fx.order(ok, 1, ""), 3, "{}")
	fx.refund(fx.order(ok, 1, ""), 4, "{}")
	fx.refund(fx.order(ok, 1, ""), 0, `{"duplicate_of": ""}`)
	if res, _ := Check(ctx, fx.actorA(), ok); !res.Transferable {
		t.Fatalf("finished / unapplied refunds must not block: %+v", res)
	}

	// 账号层面：冻结、欠费、已审核代理商
	for _, c := range []struct {
		name, sql string
		want      int
	}{
		{"账号冻结", `UPDATE tenants SET status = 2 WHERE id = $1`, code.TransferTenantFrozen},
		{"账号欠费", `UPDATE tenants SET status = 3 WHERE id = $1`, code.TransferOverdue},
	} {
		_, _ = pool.Exec(ctx, c.sql, fx.ta)
		res, _ := Check(ctx, fx.actorA(), ok)
		if res.Transferable || !hasCode(res.Reasons, c.want) {
			t.Fatalf("%s: %+v", c.name, res)
		}
		_, _ = pool.Exec(ctx, `UPDATE tenants SET status = 1 WHERE id = $1`, fx.ta)
	}
	_, _ = pool.Exec(ctx, `INSERT INTO resellers (reseller_no, tenant_id, status, company_info) VALUES ($1, $2, 2, '{}'::jsonb)`, "RS_TR_"+itoa(fx.ts), fx.ta)
	if res, _ := Check(ctx, fx.actorA(), ok); res.Transferable || !hasCode(res.Reasons, code.TransferResellerOwned) {
		t.Fatalf("reseller owned: %+v", res)
	}
	_, _ = pool.Exec(ctx, `DELETE FROM resellers WHERE tenant_id = $1`, fx.ta)

	// 发起后才出现的问题：接受时重新检查
	v, ret, _ := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: ok, Target: fx.bName})
	if ret != code.Success {
		t.Fatalf("create ok: %d", ret)
	}
	fx.order(ok, 0, "")
	if _, ret, reasons := Accept(ctx, fx.actorB(), v.Id); ret != code.TransferUnpaidOrder || !hasCode(reasons, code.TransferUnpaidOrder) {
		t.Fatalf("accept must recheck: %d %v", ret, reasons)
	}
	var owner int64
	_ = pool.QueryRow(ctx, `SELECT tenant_id FROM service_instances WHERE id = $1`, ok).Scan(&owner)
	if owner != fx.ta {
		t.Fatal("failed accept must not move the instance")
	}
}

func hasCode(list []int, c int) bool {
	for _, x := range list {
		if x == c {
			return true
		}
	}
	return false
}
