package service_instance_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/speckeys"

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
	DomainName   string         `json:"domain_name"` // 地域（资源域）名；按可用区下单的是可用区名
	RouteId      int64          `json:"route_id"`    // 线路（第三步一期；没有为 0）
	RouteName    string         `json:"route_name"`  // 线路名
	RegionName   string         `json:"region_name"` // 可用区所在的地域名（老数据选的就是地域、没有上级时为空）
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
		       COALESCE(d.name, ''), COALESCE(pd.name, ''), COALESCE(h.main_ip, ''), COALESCE(h.os_name, ''),
		       si.created_at, si.expires_at
		  FROM order_items oi
		  JOIN service_instances si ON si.id = oi.service_instance_id
		  LEFT JOIN products p ON p.id = si.product_id
		  LEFT JOIN resource_domains d ON d.id = si.domain_id
		  LEFT JOIN resource_domains pd ON pd.id = d.parent_id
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
			&specs, &billingType, &cycle, &it.DomainName, &it.RegionName, &it.MainIp, &it.OsName, &created, &expires); err != nil {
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
		// 去掉 _route_id / _domain_id 等内部键（线路、可用区另有字段）；_addons 是对外文档里的字段，保留
		it.Specs = speckeys.Response(it.Specs)
		out = append(out, it)
		rts = append(rts, rt)
	}
	rows.Close()
	if len(out) > 0 {
		lines := productline_service.ChannelLineKeys(ctx)
		for i := range out {
			out[i].ProductLine = productline_service.LineKeyOf(lines, rts[i])
		}
		fillOrderInstanceRoutes(ctx, out)
	}
	return out, code.Success
}

// RedactSecrets 返回去掉了密码类键的副本（明文和 <键>_enc 密文都去掉），给接口回显用（任务详情的
// request / result 等）。map、数组都往下找；超过深度上限的子树整个丢掉。安全检查第 1 条的双保险：
// 落库时已经保护过，回显前再去一次，库里万一有修之前落下的明文也不会回到界面上。
func RedactSecrets(v any) any { return redactAny(v, 0) }

func redactAny(v any, depth int) any {
	if depth > maxAccessDepth {
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if isPasswordKey(k) {
				continue
			}
			out[k] = redactAny(x, depth+1)
		}
		return out
	case []any:
		out := make([]any, 0, len(t))
		for _, x := range t {
			out = append(out, redactAny(x, depth+1))
		}
		return out
	default:
		return v
	}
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

// fillOrderInstanceRoutes 开通结果页补线路名与地域名（第三步一期）。
func fillOrderInstanceRoutes(ctx context.Context, out []OrderInstance) {
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].Id
	}
	routeOf := route_policy.InstanceRouteIDs(ctx, ids)
	rids := make([]int64, 0, len(routeOf))
	for _, r := range routeOf {
		rids = append(rids, r)
	}
	routes := route_policy.LoadMany(ctx, rids)
	for i := range out {
		if r := routes[routeOf[out[i].Id]]; r != nil {
			out[i].RouteId, out[i].RouteName = r.ID, r.Name
			if out[i].DomainName == "" {
				out[i].DomainName, out[i].RegionName = r.ZoneName, r.RegionName
			}
		}
	}
}
