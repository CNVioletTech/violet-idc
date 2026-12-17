package channel_service

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
)

// CodeWithTotals 后台列表一行：渠道码 + 累计看板（不限日期，口径同 stats.go）。
type CodeWithTotals struct {
	Code
	Totals   Totals `json:"totals"`
	Currency string `json:"currency"`
}

// ListWithTotals 后台渠道码列表。
func ListWithTotals(ctx context.Context) ([]CodeWithTotals, error) {
	codes, err := List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CodeWithTotals, 0, len(codes))
	for _, c := range codes {
		tot, err := AllTime(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, CodeWithTotals{Code: c, Totals: tot, Currency: currency.Base()})
	}
	return out, nil
}

// FindByID 按 ID 取渠道码。
func FindByID(ctx context.Context, id int64) (*Code, error) {
	if !dbReady() || id <= 0 {
		return nil, nil
	}
	var c string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT code FROM channel_codes WHERE id = $1`, id).Scan(&c); err != nil {
		return nil, nil
	}
	return Find(ctx, c)
}

// Binding 后台「绑定的客户」列表一行。只给后台看（管理员本来就能看客户），开放接口不出这些。
type Binding struct {
	TenantID   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	Username   string `json:"username"`
	Source     string `json:"source"`
	BoundAt    string `json:"bound_at"`
	CouponCode string `json:"coupon_code"`
	// CouponStatus 1可用 2已使用 3已过期 4已作废；0 = 没发券
	CouponStatus int16 `json:"coupon_status"`
	// Excluded 不计入统计（内部/测试账号或代理商）
	Excluded bool   `json:"excluded"`
	Orders   int64  `json:"orders"`
	Amount   string `json:"amount"`
}

// ListBindings 某个渠道码绑定的租户（新的在前）。订单数 / 金额与统计同口径。
func ListBindings(ctx context.Context, channelID int64, page, limit int) ([]Binding, int64, error) {
	out := []Binding{}
	if !dbReady() {
		return out, 0, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	if page <= 0 {
		page = 1
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM channel_bindings WHERE channel_code_id = $1`, channelID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT b.tenant_id, COALESCE(t.name, ''), COALESCE(u.username, ''), b.source,
		       to_char(b.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(cp.code, ''), COALESCE(cp.status, 0),
		       (COALESCE(t.is_internal, 0) = 1 OR EXISTS (
		          SELECT 1 FROM resellers r WHERE r.tenant_id = b.tenant_id AND r.status IN (2, 4)))
		  FROM channel_bindings b
		  LEFT JOIN tenants t ON t.id = b.tenant_id
		  LEFT JOIN users u ON u.id = t.user_id
		  LEFT JOIN coupons cp ON cp.id = b.coupon_id AND b.coupon_id > 0
		 WHERE b.channel_code_id = $1
		 ORDER BY b.id DESC LIMIT $2 OFFSET $3`, channelID, limit, (page-1)*limit)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var b Binding
		if err := rows.Scan(&b.TenantID, &b.TenantName, &b.Username, &b.Source, &b.BoundAt,
			&b.CouponCode, &b.CouponStatus, &b.Excluded); err != nil {
			rows.Close()
			return nil, 0, err
		}
		b.Amount = "0.00"
		out = append(out, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// 每个租户的订单数 / 金额：复用统计的取数与口径
	bindings, orders, err := load(ctx, channelID)
	if err != nil {
		return nil, 0, err
	}
	perTenant := tenantTotals(bindings, orders)
	for i := range out {
		if t, ok := perTenant[out[i].TenantID]; ok {
			out[i].Orders, out[i].Amount = t.Orders, t.Amount
		}
	}
	return out, total, nil
}

// tenantTotals 每个租户的计入订单数与金额（口径同 aggregate）。
func tenantTotals(bindings []bindingRow, orders []orderRow) map[int64]Totals {
	single := map[int64][]orderRow{}
	for _, o := range orders {
		single[o.TenantID] = append(single[o.TenantID], o)
	}
	out := map[int64]Totals{}
	for _, b := range bindings {
		tot, _ := aggregateAll([]bindingRow{b}, single[b.TenantID])
		out[b.TenantID] = tot
	}
	return out
}
