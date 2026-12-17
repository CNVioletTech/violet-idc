package zjmfcompat

import (
	"context"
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

func probeKey(apiKeyID int64) string { return "zjmf:probe:" + strconv.FormatInt(apiKeyID, 10) }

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

func saveProbe(ctx context.Context, apiKeyID int64, probe map[string]any) {
	if globals.CacheClient == nil {
		return
	}
	raw, _ := sonic.Marshal(probe)
	_ = globals.CacheClient.Set(ctx, probeKey(apiKeyID), string(raw), cartTTL)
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

// CartClear DELETE /zjmf/console/v1/cart
//
// 下游开通前先调它清空购物车，顺带把自己的身份（downstream_url / downstream_token /
// downstream_host_id / downstream_client_id）报过来——记下来，结算时挂到订单 extra.zjmf 上。
// 同一台下游主机重复开通时按魔方的约定回：未付订单 → data.order_id（下游直接去付款）；
// 已付 → 400「订单已开通,请勿重新开通」。
func CartClear(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	f := form(c)
	clearCart(ctx, id.APIKeyID)
	probe := downstreamParams(f)
	if len(probe) > 0 {
		probe["type"] = "default"
		saveProbe(ctx, id.APIKeyID, probe)
	}
	if oid, status, found := findDownstreamOrder(ctx, id.TenantID, str(probe, "downstream_token"), str(probe, "downstream_host_id")); found {
		switch status {
		case orderUnpaid:
			okMsg(c, "clear_cart_success", map[string]any{"order_id": oid})
			return
		case orderPaid:
			failStatus(c, 400, "订单已开通,请勿重新开通", nil)
			return
		}
	}
	okMsg(c, "clear_cart_success", nil)
}

func loadProbe(ctx context.Context, apiKeyID int64) map[string]any {
	if globals.CacheClient == nil {
		return nil
	}
	raw, err := globals.CacheClient.Get(ctx, probeKey(apiKeyID))
	if err != nil || raw == "" {
		return nil
	}
	var m map[string]any
	_ = sonic.Unmarshal([]byte(raw), &m)
	return m
}

// CartAdd POST /zjmf/console/v1/cart  表单 product_id / qty / config_options[...] / self_defined_field[...]
func CartAdd(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	f := form(c)
	pid := num(f, "product_id")
	p := loadProduct(ctx, pid)
	if p == nil {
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
		fail(c, "cycle_not_supported")
		return
	}
	cfg["cycle"] = cycle
	item := &cartItem{ProductID: pid, Qty: qty, ConfigOptions: cfg, SelfDefinedField: sub(f, "self_defined_field")}
	if err := saveCart(ctx, id.APIKeyID, item); err != nil {
		hlog.CtxErrorf(ctx, "zjmfcompat: save cart: %v", err)
		fail(c, "cart_unavailable")
		return
	}
	ok(c, map[string]any{"cart_id": 1, "product_id": pid, "qty": qty})
}

// settleCart 购物车 → 本平台订单（两种协议面共用），并把下游身份挂到 orders.extra.zjmf。
func settleCart(ctx context.Context, c *app.RequestContext, face string) (*order.CreateOrderResp, int) {
	id := ident(c)
	item := loadCart(ctx, id.APIKeyID)
	if item == nil {
		return nil, code.OrderNotFound
	}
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
	ds := loadProbe(ctx, id.APIKeyID)
	if ds == nil {
		ds = map[string]any{}
	}
	for k, v := range downstreamParams(form(c)) { // 结算时也会再报一次
		ds[k] = v
	}
	if len(ds) > 0 {
		if _, has := ds["type"]; !has {
			ds["type"] = face
		}
		extra["downstream"] = ds
	}
	setOrderZJMF(ctx, id.TenantID, resp.OrderId, extra)
	clearCart(ctx, id.APIKeyID)
	if globals.CacheClient != nil {
		_ = globals.CacheClient.Del(ctx, probeKey(id.APIKeyID))
	}
	return resp, code.OrderSuccess
}

// CartSettle POST /zjmf/console/v1/cart/settle  → order_id / amount / host_ids
//
// host_ids 返回的是订单 id（见包注释）。
func CartSettle(ctx context.Context, c *app.RequestContext) {
	resp, rc := settleCart(ctx, c, "default")
	if rc != code.OrderSuccess {
		failCode(ctx, c, rc)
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
