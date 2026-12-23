package zjmfcompat

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"google.golang.org/protobuf/types/known/structpb"
)

// downstreamParams 下游报身份用的四个参数（魔方正式字段名 downstream_*；也认不带前缀的写法）。
func downstreamParams(f map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"downstream_url", "downstream_token", "downstream_host_id", "downstream_client_id"} {
		v := str(f, k)
		if v == "" {
			v = str(f, strings.TrimPrefix(k, "downstream_"))
		}
		if v == "" && k == "downstream_host_id" {
			v = str(f, "downstream_id") // 老财务协议的叫法
		}
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// findDownstreamOrder 按下游报的 token + 主机 id 找之前下过的首购单。
func findDownstreamOrder(ctx context.Context, tenantID int64, token, hostID string) (oid int64, status int16, found bool) {
	if token == "" || hostID == "" {
		return 0, 0, false
	}
	err := globals.DB.Pool.QueryRow(ctx, `SELECT id, status FROM orders WHERE tenant_id = $1 AND type = 'new'
		AND extra->'zjmf'->'downstream'->>'downstream_token' = $2 AND extra->'zjmf'->'downstream'->>'downstream_host_id' = $3
		ORDER BY id DESC LIMIT 1`, tenantID, token, hostID).Scan(&oid, &status)
	return oid, status, err == nil
}

// beginCart 清购物车（两种协议面共用）：这台主机已经下过单就回那张单；没有就占位，等着加购和结算。
// 占不到位时已经回好失败包，ok = false。
func beginCart(ctx context.Context, c *app.RequestContext, face string) (oid int64, status int16, found, ok bool) {
	id := ident(c)
	probe := downstreamParams(form(c))
	token, host := str(probe, "downstream_token"), str(probe, "downstream_host_id")
	if len(probe) > 0 {
		probe["type"] = face
	}
	// 下过单的不用占位，也别去动别的主机正在用的购物车
	if oid, status, found = findDownstreamOrder(ctx, id.TenantID, token, host); found && blocksReorder(status) {
		return oid, status, true, true
	}
	slot, err := openCart(ctx, id.APIKeyID, probe)
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: clear cart api_key=%d host=%q: %v", id.APIKeyID, host, err)
		fail(c, err.Error())
		return 0, 0, false, false
	}
	// 等的时候，这台主机的上一次可能刚结算完
	if oid, status, found = findDownstreamOrder(ctx, id.TenantID, token, host); found && blocksReorder(status) {
		leaveCart(ctx, id.APIKeyID, slot.N)
		return oid, status, true, true
	}
	return 0, 0, false, true
}

// blocksReorder 这台主机的上一张首购单还算数（没付或已付），不能再下一张。
func blocksReorder(status int16) bool { return status == orderUnpaid || status == orderPaid }

// CartClear DELETE /zjmf/console/v1/cart
//
// 下游开通前先调它清空购物车，顺带把自己的身份（downstream_url / downstream_token /
// downstream_host_id / downstream_client_id）报过来——记下来，结算时挂到订单 extra.zjmf 上。
// 同一把密钥一次只让一台走完「清 → 加 → 结」，见 cart_slot.go。
// 同一台下游主机重复开通时按魔方的约定回：未付订单 → data.order_id（下游直接去付款）；
// 已付 → 400「订单已开通,请勿重新开通」。
func CartClear(ctx context.Context, c *app.RequestContext) {
	oid, status, found, ok := beginCart(ctx, c, "default")
	switch {
	case !ok:
	case found && status == orderUnpaid:
		okMsg(c, "clear_cart_success", map[string]any{"order_id": oid})
	case found:
		failStatus(c, 400, "订单已开通,请勿重新开通", nil)
	default:
		okMsg(c, "clear_cart_success", nil)
	}
}

// CartAdd POST /zjmf/console/v1/cart  表单 product_id / qty / config_options[...] / self_defined_field[...]
func CartAdd(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	f := form(c)
	pid := num(f, "product_id")
	p := loadProduct(ctx, pid)
	if p == nil {
		rejectCart(ctx, id.APIKeyID)
		fail(c, "product_not_found")
		return
	}
	qty := int(num(f, "qty"))
	if qty <= 0 {
		qty = 1
	}
	cfg := sub(f, "config_options")
	_, cycle := specsFromConfig(cfg)
	if cycle == "" {
		cycle = p.firstCycle()
	}
	if cycleCode(cycle) == 0 {
		rejectCart(ctx, id.APIKeyID)
		fail(c, "cycle_not_supported")
		return
	}
	cfg["cycle"] = cycle
	item := &cartItem{ProductID: pid, Qty: qty, ConfigOptions: cfg, SelfDefinedField: sub(f, "self_defined_field")}
	if _, err := addToCart(ctx, id.APIKeyID, item); err != nil {
		fail(c, err.Error())
		return
	}
	ok(c, map[string]any{"cart_id": 1, "product_id": pid, "qty": qty})
}

// settleCart 购物车 → 本平台订单（两种协议面共用），并把下游身份挂到 orders.extra.zjmf。
// 没成时已经回好失败包，返回 nil。
func settleCart(ctx context.Context, c *app.RequestContext, face string) *order.CreateOrderResp {
	if refuseSpend(ctx, c) {
		return nil
	}
	id := ident(c)
	f := form(c)
	now := downstreamParams(f) // 结算时会再报一次身份
	slot, item, err := takeCart(ctx, id.APIKeyID, now, cartPos(f))
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: settle cart api_key=%d host=%q: %v", id.APIKeyID, str(now, "downstream_host_id"), err)
		if errors.Is(err, errCartEmpty) {
			failCode(ctx, c, code.OrderNotFound)
		} else {
			fail(c, err.Error())
		}
		return nil
	}
	resp, rc := orderFromCart(ctx, c, face, item, slot.Downstream, now)
	if rc != code.OrderSuccess {
		putBackCart(ctx, id.APIKeyID, slot.N)
		failCode(ctx, c, rc)
		return nil
	}
	closeCart(ctx, id.APIKeyID, slot.N)
	return resp
}

// cartPos 老财务的下游结算时带回来的购物车位置（pos[0]），就是加购时给它的 data.i。
// 有的下游不管加购回了什么都写死 0（「就一件，取第一件」），当没带。
func cartPos(f map[string]any) string {
	p := str(f, "pos")
	switch v := f["pos"].(type) {
	case []any:
		if len(v) > 0 {
			p = str(map[string]any{"0": v[0]}, "0")
		}
	case map[string]any:
		p = str(v, "0")
	}
	if p == "0" {
		return ""
	}
	return p
}

// orderFromCart 按购物车里的商品建订单。reported 是清购物车时报的身份，now 是结算时报的。
func orderFromCart(ctx context.Context, c *app.RequestContext, face string, item *cartItem, reported, now map[string]any) (*order.CreateOrderResp, int) {
	id := ident(c)
	p := loadProduct(ctx, item.ProductID)
	if p == nil {
		return nil, code.ProductNotFound
	}
	specs, cycle := specsFromConfig(item.ConfigOptions)
	cyc := cycleCode(cycle)
	if cyc == 0 {
		return nil, code.InvalidBillingCycle
	}
	st, err := structpb.NewStruct(specs)
	if err != nil {
		return nil, code.OrderCreateFailed
	}
	q := int32(item.Qty)
	resp, rc := order_service.Get().CreateOrder(ctx, c, &order.CreateOrderReq{
		ProductId: item.ProductID, Specs: st, BillingType: billingTypePrepaid, BillingCycle: &cyc, Quantity: &q,
	})
	if rc != code.OrderSuccess || resp == nil || resp.OrderId == 0 {
		hlog.CtxWarnf(ctx, "zjmfcompat: CreateOrder tenant=%d product=%d rc=%d", id.TenantID, item.ProductID, rc)
		if rc == code.OrderSuccess {
			rc = code.OrderCreateFailed
		}
		return nil, rc
	}
	extra := map[string]any{
		"created_via": "zjmf", "face": face, "api_key_id": id.APIKeyID, "notes": "",
		"config_options": item.ConfigOptions, "self_defined_field": item.SelfDefinedField,
	}
	// 通用位置（与来源无关）：核心开通时从这里取，带到实例并交给开通渠道
	if len(item.SelfDefinedField) > 0 {
		setOrderCustomFields(ctx, id.TenantID, resp.OrderId, item.SelfDefinedField)
	}
	ds := map[string]any{}
	for _, m := range []map[string]any{reported, now} {
		for k, v := range m {
			ds[k] = v
		}
	}
	if len(ds) > 0 {
		if _, has := ds["type"]; !has {
			ds["type"] = face
		}
		extra["downstream"] = ds
	}
	setOrderZJMF(ctx, id.TenantID, resp.OrderId, extra)
	return resp, code.OrderSuccess
}

// CartSettle POST /zjmf/console/v1/cart/settle  → order_id / amount / host_ids
//
// host_ids 返回的是订单 id（见包注释）。
func CartSettle(ctx context.Context, c *app.RequestContext) {
	resp := settleCart(ctx, c, "default")
	if resp == nil {
		return
	}
	ok(c, map[string]any{
		"order_id": resp.OrderId, "order_no": resp.OrderNo, "amount": resp.PayableAmount,
		"host_ids": []int64{resp.OrderId},
	})
}

// setOrderCustomFields 写 orders.extra.custom_fields（provisionNew 会带到实例上）。
func setOrderCustomFields(ctx context.Context, tenantID, orderID int64, fields map[string]any) {
	raw, _ := sonic.Marshal(fields)
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE orders SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{custom_fields}', $3::jsonb, true)
		 WHERE id = $1 AND tenant_id = $2`, orderID, tenantID, string(raw)); err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: set orders.extra.custom_fields order=%d: %v", orderID, err)
	}
}

// setOrderZJMF 合并写 orders.extra.zjmf。
func setOrderZJMF(ctx context.Context, tenantID, orderID int64, patch map[string]any) {
	raw, _ := sonic.Marshal(patch)
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE orders SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{zjmf}', COALESCE(extra->'zjmf', '{}'::jsonb) || $3::jsonb, true)
		 WHERE id = $1 AND tenant_id = $2`, orderID, tenantID, string(raw))
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: set orders.extra.zjmf order=%d: %v", orderID, err)
	}
}

// Pay POST /zjmf/console/v1/pay  表单 id / gateway（只支持 credit = 余额）
func Pay(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	f := form(c)
	oid := num(f, "id")
	var status int16
	var amount string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT status, payable_amount::text FROM orders WHERE id = $1 AND tenant_id = $2`, oid, id.TenantID).Scan(&status, &amount)
	if err != nil {
		fail(c, "order_not_found")
		return
	}
	paid := func() {
		okRaw(c, map[string]any{"msg": "buy_success", "code": "Paid", "data": map[string]any{"id": oid, "amount": amount, "gateway": "credit"}})
	}
	switch status {
	case orderPaid:
		paid() // 幂等：下游重试
		return
	case orderCancelled, orderRefunded, orderClosed:
		fail(c, "order_cancelled")
		return
	}
	if refuseSpend(ctx, c) { // 放在「已付」之后：付过的单下游重试仍回已付
		return
	}
	resp, rc := order_service.Get().PayOrder(ctx, c, &order.PayOrderReq{Id: oid, PayMethod: "balance"})
	if rc != code.OrderSuccess || resp == nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: PayOrder order=%d tenant=%d rc=%d", oid, id.TenantID, rc)
		failCode(ctx, c, rc)
		return
	}
	if resp.PayStatus != "paid" {
		fail(c, "pay_pending")
		return
	}
	paid()
}

// Credit GET /zjmf/console/v1/credit → 余额
func Credit(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	var balance string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, id.TenantID).Scan(&balance)
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: credit tenant=%d: %v", id.TenantID, err)
		balance = "0"
	}
	ok(c, map[string]any{"credit": balance, "balance": balance})
}

// OrderDetail GET /zjmf/console/v1/order/:id
//
// 下游用它找回「探针说已有未付订单」时的主机 id：data.items[].host_id + data.status。
func OrderDetail(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	oid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var status int16
	var amount, orderNo, typ string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT status, payable_amount::text, order_no, type FROM orders WHERE id = $1 AND tenant_id = $2`, oid, id.TenantID).
		Scan(&status, &amount, &orderNo, &typ)
	if err != nil {
		fail(c, "order_not_found")
		return
	}
	items := []map[string]any{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, product_id, COALESCE(product_name, ''), COALESCE(service_instance_id, 0), amount::text FROM order_items WHERE order_id = $1 ORDER BY id`, oid)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var itemID, productID, siID int64
			var name, amt string
			if rows.Scan(&itemID, &productID, &name, &siID, &amt) != nil {
				continue
			}
			hostID := int64(0)
			if typ == "new" {
				hostID = oid // 主机 id = 首购订单 id
			}
			items = append(items, map[string]any{
				"id": itemID, "product_id": productID, "product_name": name, "host_id": hostID, "instance_id": siID, "amount": amt,
			})
		}
	}
	ok(c, map[string]any{
		"id": oid, "order_no": orderNo, "status": orderStatusWord(status), "amount": amount, "type": typ, "items": items,
		"order": map[string]any{"id": oid, "order_no": orderNo, "status": orderStatusWord(status), "amount": amount, "type": typ},
	})
}
