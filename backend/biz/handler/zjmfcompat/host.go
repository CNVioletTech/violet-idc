package zjmfcompat

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// normCycle 机器上存的周期可能是老写法（half_yearly、6m…），统一成方案用的名字；两年付这类不在别名表里的照原样。
func normCycle(c string) string {
	if n := pricing_service.NormalizeCycle(c); n != "" {
		return n
	}
	return c
}

func orderNotes(ctx context.Context, orderID int64) string {
	var notes string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra->'zjmf'->>'notes', '') FROM orders WHERE id = $1`, orderID).Scan(&notes)
	return notes
}

func productName(ctx context.Context, id int64) string {
	var name string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT name FROM products WHERE id = $1`, id).Scan(&name)
	return name
}

func instanceSpecs(ctx context.Context, instanceID int64) map[string]any {
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(specs, '{}'::jsonb)::text FROM service_instances WHERE id = $1`, instanceID).Scan(&raw); err != nil {
		return map[string]any{}
	}
	var m map[string]any
	if sonic.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return map[string]any{}
	}
	return m
}

// hostPayload 魔方 host 对象（字段名照魔方，下游按名取）。
func hostPayload(ctx context.Context, h *hostRef) map[string]any {
	cycle := normCycle(h.BillingCycle)
	name := h.ProductName
	if name == "" {
		name = productName(ctx, h.ProductID)
	}
	return map[string]any{
		"id": h.OrderID, "order_id": h.OrderID, "instance_id": h.InstanceID,
		"product_id": h.ProductID, "product_name": name, "name": h.Name,
		"status": h.mfStatus(), "domainstatus": h.mfStatus(),
		"billing_cycle": cycle, "billing_cycle_name": cycleZH[cycle], "billingcycle": cycleZH[cycle],
		"first_payment_amount": h.CurrentPrice, "renew_amount": h.CurrentPrice, "amount": h.CurrentPrice,
		"active_time": unix(h.PurchasedAt), "due_time": unix(h.ExpiresAt), "create_time": unix(h.PurchasedAt),
		"client_notes": orderNotes(ctx, h.OrderID),
	}
}

// mustHost 下游要的这台主机；不是它的、过户走了的回「主机不存在」并返回 nil。
func mustHost(ctx context.Context, c *app.RequestContext, orderID int64) *hostRef {
	id := ident(c)
	h, err := resolveHost(ctx, id.TenantID, orderID)
	if err != nil || h.Transferred {
		fail(c, "host_not_found")
		return nil
	}
	return h
}

// notTransferredSQL 订单 o 开出来的机器没有过户给别人。
const notTransferredSQL = `NOT EXISTS (SELECT 1 FROM order_items i JOIN service_instances si ON si.id = i.service_instance_id
	WHERE i.order_id = o.id AND si.tenant_id <> o.tenant_id)`

// HostList GET /zjmf/console/v1/host  可选 client_notes / page / limit
func HostList(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	f := form(c)
	notes := str(f, "client_notes")
	page, limit := int(num(f, "page")), int(num(f, "limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var count int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders o WHERE o.tenant_id = $1 AND o.type = 'new' AND o.extra ? 'zjmf'
		AND ($2 = '' OR o.extra->'zjmf'->>'notes' = $2) AND `+notTransferredSQL, id.TenantID, notes).Scan(&count)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT o.id FROM orders o WHERE o.tenant_id = $1 AND o.type = 'new' AND o.extra ? 'zjmf'
		AND ($2 = '' OR o.extra->'zjmf'->>'notes' = $2) AND `+notTransferredSQL+` ORDER BY o.id DESC LIMIT $3 OFFSET $4`, id.TenantID, notes, limit, (page-1)*limit)
	list := []map[string]any{}
	if err == nil {
		var ids []int64
		for rows.Next() {
			var oid int64
			if rows.Scan(&oid) == nil {
				ids = append(ids, oid)
			}
		}
		rows.Close()
		for _, oid := range ids {
			if h, err := resolveHost(ctx, id.TenantID, oid); err == nil {
				list = append(list, hostPayload(ctx, h))
			}
		}
	}
	ok(c, map[string]any{"list": list, "count": count, "page": page, "limit": limit})
}

// HostDetail GET /zjmf/console/v1/host/:hid
func HostDetail(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil {
		return
	}
	ok(c, map[string]any{"host": hostPayload(ctx, h), "self_defined_field": []any{}})
}

// hostIPData 魔方 host_ip：dedicate_ip + 逗号分隔的 assign_ip + ip_num。
func hostIPData(ctx context.Context, h *hostRef) map[string]any {
	mainIP, extraRaw, v6Raw := "", "[]", "[]"
	if h.InstanceID > 0 {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(main_ip, ''), COALESCE(extra_ips, '[]'::jsonb)::text, COALESCE(ipv6, '[]'::jsonb)::text
			FROM service_instance_hosts WHERE service_instance_id = $1`, h.InstanceID).Scan(&mainIP, &extraRaw, &v6Raw)
	}
	var extra, v6 []any
	_ = sonic.Unmarshal([]byte(extraRaw), &extra)
	_ = sonic.Unmarshal([]byte(v6Raw), &v6)
	if v6 == nil {
		v6 = []any{}
	}
	assign := make([]string, 0, len(extra))
	for _, ip := range extra {
		if s, _ := ip.(string); s != "" {
			assign = append(assign, s)
		}
	}
	ipNum := len(assign)
	if mainIP != "" {
		ipNum++
	}
	return map[string]any{"dedicate_ip": mainIP, "assign_ip": strings.Join(assign, ","), "ip_num": ipNum, "ipv6": v6}
}

// HostIP GET /zjmf/console/v1/host/:hid/ip
func HostIP(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil {
		return
	}
	ok(c, hostIPData(ctx, h))
}

// HostNotes PUT /zjmf/console/v1/host/:hid/notes  表单 notes
func HostNotes(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil {
		return
	}
	f := form(c)
	notes := str(f, "notes")
	if notes == "" {
		notes = str(f, "client_notes")
	}
	setOrderZJMF(ctx, ident(c).TenantID, h.OrderID, map[string]any{"notes": notes})
	ok(c, nil)
}

func requireInstance(c *app.RequestContext, h *hostRef) bool {
	if h.InstanceID == 0 {
		fail(c, "host_not_active")
		return false
	}
	if h.Status == 4 {
		fail(c, "主机已删除")
		return false
	}
	return true
}

// suspendHost 下游请求暂停。note 照旧写进管理员内部备注；downstreamReason 是下游带来的原因原文（可以为空），
// 接在给客户看的暂停原因「你的对接系统请求暂停了这台实例」后面（#100）。
func suspendHost(ctx context.Context, c *app.RequestContext, h *hostRef, note, downstreamReason string) int {
	if h.Status == 2 {
		return code.Success // 幂等
	}
	_, rc := service_instance_service.Get().SuspendForDownstream(ctx, c, h.InstanceID, note, downstreamReason)
	if rc == code.ServiceInstanceSuspended {
		return code.Success
	}
	return rc
}

// unsuspendHost 下游请求恢复（三个入口都走这里）：只恢复它自己停的，平台停的不归它解（见 UnsuspendForDownstream）。
func unsuspendHost(ctx context.Context, c *app.RequestContext, h *hostRef) int {
	if h.Status == 1 {
		return code.Success
	}
	_, rc := service_instance_service.Get().UnsuspendForDownstream(ctx, c, h.InstanceID)
	return rc
}

// failUnsuspend 恢复失败的回包。平台停的回 cannot_unsuspend_from_upstream：魔方 v10 下游认得这句。
func failUnsuspend(ctx context.Context, c *app.RequestContext, rc int) {
	if rc == code.ServiceInstanceForbidden {
		fail(c, "cannot_unsuspend_from_upstream")
		return
	}
	failCode(ctx, c, rc)
}

// terminateHost 魔方的「退款/删除」= 走本平台正常的实例删除流程（解绑资源、停止计费）。
func terminateHost(ctx context.Context, c *app.RequestContext, h *hostRef, reason string) int {
	_, rc := service_instance_service.Get().DeleteServiceInstance(ctx, c, &service_instance.DeleteServiceInstanceReq{Id: h.InstanceID, Reason: &reason})
	if rc == code.ServiceInstanceSuccess {
		return code.Success
	}
	return rc
}

// HostSuspend POST /zjmf/console/v1/host/:hid/module/suspend  表单 suspend_type / suspend_reason
func HostSuspend(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil || !requireInstance(c, h) {
		return
	}
	f := form(c)
	raw := str(f, "suspend_reason")
	reason := raw
	if reason == "" {
		reason = "下游暂停"
	}
	if t := str(f, "suspend_type"); t != "" {
		reason += " [" + t + "]"
	}
	if rc := suspendHost(ctx, c, h, reason, raw); rc != code.Success {
		failCode(ctx, c, rc)
		return
	}
	ok(c, nil)
}

// HostUnsuspend POST /zjmf/console/v1/host/:hid/module/unsuspend
func HostUnsuspend(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil || !requireInstance(c, h) {
		return
	}
	if rc := unsuspendHost(ctx, c, h); rc != code.Success {
		failUnsuspend(ctx, c, rc)
		return
	}
	ok(c, nil)
}

// Refund POST /zjmf/console/v1/refund  表单 host_id / suspend_reason / type
func Refund(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	h := mustHost(ctx, c, num(f, "host_id"))
	if h == nil {
		return
	}
	if h.InstanceID == 0 {
		fail(c, "host_not_active")
		return
	}
	if h.Status == 4 {
		fail(c, "主机已退订") // 带「已」：下游插件视为已经完成
		return
	}
	reason := str(f, "suspend_reason")
	if reason == "" {
		reason = str(f, "reason")
	}
	if reason == "" {
		reason = "下游退订"
	}
	if rc := terminateHost(ctx, c, h, reason); rc != code.Success {
		hlog.CtxWarnf(ctx, "zjmfcompat: refund instance=%d rc=%d", h.InstanceID, rc)
		failCode(ctx, c, rc)
		return
	}
	ok(c, map[string]any{"host_id": h.OrderID, "status": "Deleted"})
}

// RefundPage GET /zjmf/console/v1/refund?host_id=  退订页配置项（本平台没有可退的配置项，回空）
func RefundPage(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, num(form(c), "host_id"))
	if h == nil {
		return
	}
	ok(c, map[string]any{"config_option": []any{}, "host_id": h.OrderID, "status": h.mfStatus()})
}

// renewPrice 机器自己这个周期续费收多少，和真续费同一个算法（方案另配的续费价优先，再是机器现价）。
// 迁移来的机器规格取值可能认不出来（「2核」）、算不出价，但续费不靠它算，不能因此不让下游续。
func renewPrice(ctx context.Context, h *hostRef, pl planRow) string {
	if v := service_instance_service.RenewPerCycle(ctx, h.InstanceID); money.IsPositive(v) {
		return v
	}
	return pl.Price
}

// HostRenewPage GET /zjmf/console/v1/host/:hid/renew  → data.host = 各周期价目
func HostRenewPage(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil || !requireInstance(c, h) {
		return
	}
	p := loadProduct(ctx, h.ProductID)
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	specs := instanceSpecs(ctx, h.InstanceID)
	current := normCycle(h.BillingCycle)
	list := make([]map[string]any, 0, len(p.Plans))
	noPrice := ""
	for _, pl := range p.Plans {
		final, base, why := quote(ctx, c, p, pl.Cycle, specs, 1)
		if why != "" { // 算不出价的周期不列
			if noPrice = why; pl.Cycle != current {
				continue
			}
			final = renewPrice(ctx, h, pl)
			base = final
		}
		list = append(list, map[string]any{
			"billing_cycle": cycleZH[pl.Cycle], "cycle": pl.Cycle, "price": final, "price_save": final, "base_price": base,
			"client_level_discount": "0", "duration": cycleDuration(pl.Cycle), "current": pl.Cycle == current,
		})
	}
	if len(list) == 0 && noPrice != "" {
		fail(c, noPrice)
		return
	}
	ok(c, map[string]any{"host": list, "current": cycleZH[current], "due_time": unix(h.ExpiresAt)})
}

// HostRenew POST /zjmf/console/v1/host/:hid/renew  表单 billing_cycle（中文名或周期 key）
//
// 返回 code Unpaid + data.id（续费订单），下游随后 POST /console/v1/credit {id,use:1}
// 或 POST /console/v1/pay {id,gateway:credit} 用余额支付。
func HostRenew(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil || !requireInstance(c, h) || refuseSpend(ctx, c) {
		return
	}
	f := form(c)
	cycle := strings.TrimSpace(str(f, "billing_cycle"))
	if z := cycleFromZH(cycle); z != "" {
		cycle = z
	}
	if cycle == "" {
		cycle = normCycle(h.BillingCycle)
	}
	cyc := cycleCode(cycle)
	if cyc == 0 {
		fail(c, "cycle_not_supported")
		return
	}
	periods := int32(num(f, "periods"))
	if periods <= 0 {
		periods = 1
	}
	resp, rc := service_instance_service.Get().RenewServiceInstance(ctx, c, &service_instance.RenewServiceInstanceReq{Id: h.InstanceID, BillingCycle: cyc, Periods: &periods})
	if (rc != code.ServiceInstanceSuccess && rc != code.Success) || resp == nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: renew instance=%d cycle=%s rc=%d", h.InstanceID, cycle, rc)
		failCode(ctx, c, rc)
		return
	}
	data := map[string]any{"id": resp.OrderId, "order_no": resp.OrderNo, "amount": resp.PayableAmount, "host_id": h.OrderID}
	if resp.OrderId == 0 {
		okRaw(c, map[string]any{"code": "Paid", "data": data})
		return
	}
	okRaw(c, map[string]any{"code": "Unpaid", "data": data})
}

// CreditApply POST /zjmf/console/v1/credit  表单 id / use=1 → 用余额付掉该订单
func CreditApply(ctx context.Context, c *app.RequestContext) {
	Pay(ctx, c)
}
