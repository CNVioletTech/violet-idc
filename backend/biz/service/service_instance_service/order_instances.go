package service_instance_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// OrderInstance 开通结果页上的一台实例（GET /api/v1/orders/:id/instances）。
type OrderInstance struct {
	Id           int64          `json:"id"`
	InstanceNo   string         `json:"instance_no"`
	Name         string         `json:"name"`
	Status       int16          `json:"status"` // 0 待开通 1 运行中 2 已暂停 3 已过期 4 已终止
	ProductId    int64          `json:"product_id"`
	ProductName  string         `json:"product_name"`
	ProductLine  string         `json:"product_line"` // 业务线 key：「进入实例」跳 /<key>/instances/<id>
	Specs        map[string]any `json:"specs"`        // 下单时的规格快照，密码类字段已去掉
	BillingType  int32          `json:"billing_type"`
	BillingCycle int32          `json:"billing_cycle"`
	DomainName   string         `json:"domain_name"` // 地域（资源域）名
	MainIp       string         `json:"main_ip"`
	OsName       string         `json:"os_name"`
	CreatedAt    string         `json:"created_at"`
	ExpireAt     string         `json:"expire_at"`
}

// OrderInstances 这张订单开出来的实例：只查本租户的订单（别人的单 = 订单不存在），
// 按明细顺序，购物车一次买多台时每台一项；还没建出实例的明细不返回（前端轮询）。
func OrderInstances(ctx context.Context, tenantID, orderID int64) ([]OrderInstance, int) {
	out := []OrderInstance{}
	if tenantID <= 0 || orderID <= 0 {
		return out, code.OrderNotFound
	}
	var owner int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id FROM orders WHERE id = $1`, orderID).Scan(&owner); err != nil || owner != tenantID {
		return out, code.OrderNotFound
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.name, COALESCE(si.identifier, ''), si.status, si.product_id,
		       COALESCE(NULLIF(oi.product_name, ''), p.name, ''), COALESCE(p.resource_type_id, 0),
		       COALESCE(oi.specs_snapshot, '{}'::jsonb)::text, si.billing_type, COALESCE(si.billing_cycle, ''),
		       COALESCE(d.name, ''), COALESCE(h.main_ip, ''), COALESCE(h.os_name, ''),
		       si.created_at, si.expires_at
		  FROM order_items oi
		  JOIN service_instances si ON si.id = oi.service_instance_id
		  LEFT JOIN products p ON p.id = si.product_id
		  LEFT JOIN resource_domains d ON d.id = si.domain_id
		  LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		 WHERE oi.order_id = $1 AND si.tenant_id = $2 AND si.deleted_at IS NULL
		 ORDER BY oi.id`, orderID, tenantID)
	if err != nil {
		hlog.CtxErrorf(ctx, "order instances: order=%d: %v", orderID, err)
		return out, code.DBQueryFailed
	}
	defer rows.Close()
	rts := []int64{}
	seen := map[int64]bool{}
	for rows.Next() {
		var (
			it                  OrderInstance
			ident, specs, cycle string
			billingType         string
			rt                  int64
			created             time.Time
			expires             zeronull.Timestamptz
		)
		if err := rows.Scan(&it.Id, &it.Name, &ident, &it.Status, &it.ProductId, &it.ProductName, &rt,
			&specs, &billingType, &cycle, &it.DomainName, &it.MainIp, &it.OsName, &created, &expires); err != nil {
			hlog.CtxWarnf(ctx, "order instances: scan: %v", err)
			continue
		}
		if seen[it.Id] {
			continue // 同一台实例挂了多条明细（续费、变配单）只出一次
		}
		seen[it.Id] = true
		it.InstanceNo = InstanceNoOf(&entity.ServiceInstance{Name: it.Name, Identifier: zeronull.Text(ident)})
		it.BillingType = billingTypeStrToInt(billingType)
		it.BillingCycle = pricing_service.CycleCodeLoose(cycle)
		it.CreatedAt = formatTime(created)
		it.ExpireAt = formatTime(time.Time(expires))
		it.Specs = map[string]any{}
		_ = sonic.UnmarshalString(specs, &it.Specs)
		dropSecrets(it.Specs, 0)
		out = append(out, it)
		rts = append(rts, rt)
	}
	rows.Close()
	if len(out) > 0 {
		lines := productline_service.ChannelLineKeys(ctx)
		for i := range out {
			out[i].ProductLine = productline_service.LineKeyOf(lines, rts[i])
		}
	}
	return out, code.Success
}

// dropSecrets 递归删掉密码类键（root_password、密码…）：结果页只显示配置，不回显下单时填的密码。
func dropSecrets(m map[string]any, depth int) {
	if depth > maxAccessDepth {
		return
	}
	for k, v := range m {
		if isPasswordKey(k) {
			delete(m, k)
			continue
		}
		if nested, ok := v.(map[string]any); ok {
			dropSecrets(nested, depth+1)
		}
	}
}
