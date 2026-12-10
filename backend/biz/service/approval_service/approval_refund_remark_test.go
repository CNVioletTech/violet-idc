package approval_service_test

// 退款方式不会再被审批备注盖掉（批次 C 收尾第二轮修复）：
//
//   - 去向只看申请时存下的退款方式和原支付渠道，审批备注不参与判断——备注里写 "original"
//     不会让退余额的变成原路退，写 "balance" 也不会反过来（原接口与审批中心最后一步都一样）。
//   - 退款方式申请时另存在 refunds.extra.refund_method，审批 / 驳回都不动它；接口的 refund_method 字段有值。
//     remark 的用法不变：审批备注、驳回原因照旧写在 remark 里（前端靠它显示驳回原因）。
//   - 老退款单（extra 里没有退款方式）判断去向时退回读 remark，结果不变。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// offlinePaidRefund 一张对公转账付款的订单（已支付）+ 指定退款方式的退款申请。
// 选对公转账是因为它既能原路退（插件只登记退款单、由财务线下打款，不出网），也能退到余额，两条路都走得通。
func (f *fixture) offlinePaidRefund(amount, method string) int64 {
	f.t.Helper()
	orderID := int64(7_000_000_000) + time.Now().UnixNano()%1e9
	var payID int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status, paid_at, created_at, updated_at)
		VALUES ($1, $2, 'pay', $3::numeric, 'offline', 'offline', 'order', $4, 1, NOW(), NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("APVR%s%d", f.sfx, f.next()), f.tenantID, amount, orderID).Scan(&payID); err != nil {
		f.t.Fatalf("支付单: %v", err)
	}
	f.exec(`INSERT INTO transaction_records (tenant_id, type, amount, payment_id, related_type, related_id, description)
		VALUES ($1, 'payment', $2::numeric, $3, 'order', $4, '测试对公转账收款')`, f.tenantID, amount, payID, orderID)
	rf, rc := repo.NewPaymentRepo().CreateRefund(f.ctx, &repo.CreateRefundReq{
		TenantId: f.tenantID, PaymentId: payID, RefundAmount: amount, Reason: "测试退款", RefundMethod: method,
	})
	if rc != code.Success || rf == nil {
		f.t.Fatalf("退款申请失败 code=%d", rc)
	}
	f.docs["refund"] = append(f.docs["refund"], rf.Id)
	return rf.Id
}

type refundOutcome struct {
	method    string // extra.refund_method
	status    int64
	remark    string
	gatewayID string
	credits   int64 // 这张退款单写了几条入账流水（退到余额才有）
}

func (f *fixture) refundOutcome(id int64) refundOutcome {
	var o refundOutcome
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		SELECT COALESCE(r.extra->>'refund_method', ''), r.status::bigint, COALESCE(r.remark, ''), COALESCE(r.gateway_refund_id, ''),
		       (SELECT COUNT(*) FROM asset_transactions a WHERE a.related_type = 'refund' AND a.related_id = r.id AND a.type = 'credit')
		  FROM refunds r WHERE r.id = $1`, id).Scan(&o.method, &o.status, &o.remark, &o.gatewayID, &o.credits); err != nil {
		f.t.Fatalf("读退款单: %v", err)
	}
	return o
}

func TestRefundMethodSurvivesApprovalRemark(t *testing.T) {
	f := setup(t)
	if err := globals.InitPluginManager(context.Background()); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	// 对公转账插件要可用（原路退回走它）；测完还原
	was := globals.PluginManager.IsEnabled("offline")
	if err := globals.PluginManager.SetEnabled(f.ctx, "offline", true); err != nil {
		t.Skipf("skip: 启用对公转账插件失败: %v", err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), "offline", was) })
	a := f.admin(f.role("财务专员", append([]string{"admin:refunds::get"}, finAuthorities...)...))

	// 1) 客户选「退到余额」，管理员审批备注里写 original：钱仍退到余额，备注不影响去向
	r1 := f.offlinePaidRefund("20", "balance")
	if o := f.refundOutcome(r1); o.remark != "balance" {
		t.Fatalf("申请时退款方式存在 remark 里，得到 %q", o.remark)
	}
	before := f.balance()
	mustOK(t, "原接口通过（备注写 original）", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", r1), map[string]any{"remark": "请原路退回 original"}))
	o1 := f.refundOutcome(r1)
	if o1.status != 3 || !strings.HasPrefix(o1.gatewayID, "INTERNAL_") || o1.credits != 1 || num(t, f.balance())-num(t, before) != 20 {
		t.Fatalf("应仍退到余额（INTERNAL_、一条入账流水、余额 +20），得到 %+v 余额 %s→%s", o1, before, f.balance())
	}
	if o1.method != "balance" || o1.remark != "请原路退回 original" {
		t.Fatalf("审批后退款方式应仍是 balance（remark 照旧是审批备注），得到 %+v", o1)
	}

	// 2) 客户选「原路退回」，审批中心最后一步意见写 balance：仍原路退（对公转账登记退款单），余额不动
	r2 := f.offlinePaidRefund("30", "original")
	before = f.balance()
	mustOK(t, "审批中心通过（意见写 balance）", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r2), map[string]any{"comment": "退到余额 balance"}))
	o2 := f.refundOutcome(r2)
	if o2.status != 3 || !strings.HasPrefix(o2.gatewayID, "offline-") || o2.credits != 0 || f.balance() != before {
		t.Fatalf("应仍原路退回（offline- 回执、没有入账流水、余额不变），得到 %+v 余额 %s→%s", o2, before, f.balance())
	}
	if o2.method != "original" {
		t.Fatalf("审批中心通过后退款方式应仍是 original，得到 %+v", o2)
	}

	// 3) 不填备注：退款方式留在 remark 里
	r3 := f.offlinePaidRefund("10", "balance")
	mustOK(t, "原接口通过（不填备注）", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", r3), nil))
	if o3 := f.refundOutcome(r3); o3.method != "balance" || !strings.HasPrefix(o3.gatewayID, "INTERNAL_") {
		t.Fatalf("不填备注时退款方式保留，得到 %+v", o3)
	}

	// 4) 接口上：refund_method 有值；remark 仍是审批备注
	d := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/refunds/%d", r1), nil)
	mustOK(t, "退款详情", d)
	if d.Data["refund_method"] != "balance" || d.Data["remark"] != "请原路退回 original" {
		t.Fatalf("详情里 refund_method 应为 balance、remark 为审批备注，得到 %v / %v", d.Data["refund_method"], d.Data["remark"])
	}

	// 5) 驳回：驳回原因照旧在 remark / reject_reason 里，退款方式不丢
	r4 := f.offlinePaidRefund("6", "original")
	mustOK(t, "原接口驳回", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/reject", r4), map[string]any{"reject_reason": "超过退款期限"}))
	d4 := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/refunds/%d", r4), nil)
	if d4.Data["reject_reason"] != "超过退款期限" || d4.Data["refund_method"] != "original" {
		t.Fatalf("驳回后 reject_reason 照旧、退款方式仍在，得到 %v / %v", d4.Data["reject_reason"], d4.Data["refund_method"])
	}

	// 6) 老退款单（extra 里没有退款方式，只在 remark 里）：去向仍按 remark 判断，未处理时接口也能显示
	r5 := f.offlinePaidRefund("7", "balance")
	f.exec(`UPDATE refunds SET extra = NULL WHERE id = $1`, r5)
	if d5 := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/refunds/%d", r5), nil); d5.Data["refund_method"] != "balance" {
		t.Fatalf("未处理的老退款单从 remark 取退款方式，得到 %v", d5.Data["refund_method"])
	}
	before = f.balance()
	mustOK(t, "老退款单审批（备注写 original）", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", r5), map[string]any{"remark": "original"}))
	if o5 := f.refundOutcome(r5); !strings.HasPrefix(o5.gatewayID, "INTERNAL_") || o5.credits != 1 || num(t, f.balance())-num(t, before) != 7 {
		t.Fatalf("老退款单仍按 remark 里的 balance 退到余额，得到 %+v", o5)
	}
}
