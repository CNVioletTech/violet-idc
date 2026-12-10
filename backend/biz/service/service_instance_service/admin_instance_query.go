package service_instance_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// adminInstanceFilter 管理端实例列表的全部筛选条件（AND 叠加）。
//
// 以前按「带没带主机筛选 / 带没带线路」分三条路查，各走各的：带了 IP 就把 product_id、名称、实例编号悄悄丢掉，
// 带了线路就不认 IP——商品列表「在用」数字链过来（?product_id=）再按 IP 一搜，筛出来的是全站这个 IP 的实例。
// 现在一条 SQL，所有条件一起生效；线路、主机、上游到期都是 1:1 表，按需 JOIN，不会把一台实例算成多行。
type adminInstanceFilter struct {
	TenantID      *int64
	ProductID     *int64
	Status        *int32
	BillingType   string // service_instances.billing_type（prepaid / postpaid / one_time），空 = 不筛
	Name          string
	InstanceNo    string
	RouteID       int64
	Host          *HostFilter // 主机维度（IP / 云主机 ID / 渠道 / 开通状态），nil = 不筛
	UpstreamFirst bool        // 只看上游先到期的（口径见 upstreamFirstSQL）
}

// adminListInstances 按 adminInstanceFilter 分页查实例（新→旧）。
func adminListInstances(ctx context.Context, f adminInstanceFilter, page, limit int32) ([]entity.ServiceInstance, int64) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return []entity.ServiceInstance{}, 0
	}
	joins := ""
	where := []string{"si.deleted_at IS NULL"}
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return itoaArg(len(args))
	}
	if f.TenantID != nil {
		where = append(where, "si.tenant_id = "+arg(*f.TenantID))
	}
	if f.ProductID != nil {
		where = append(where, "si.product_id = "+arg(*f.ProductID))
	}
	if f.Status != nil {
		where = append(where, "si.status = "+arg(*f.Status))
	}
	if f.BillingType != "" {
		where = append(where, "si.billing_type = "+arg(f.BillingType))
	}
	if f.Name != "" {
		where = append(where, "si.name ILIKE "+arg("%"+f.Name+"%"))
	}
	if f.InstanceNo != "" {
		where = append(where, "si.identifier ILIKE "+arg("%"+f.InstanceNo+"%"))
	}
	if f.RouteID > 0 {
		joins += " JOIN service_instance_routes sir ON sir.service_instance_id = si.id"
		where = append(where, "sir.route_id = "+arg(f.RouteID))
	}
	if h := f.Host; h != nil {
		joins += " JOIN service_instance_hosts h ON h.service_instance_id = si.id"
		if h.IP != "" {
			p := arg("%" + h.IP + "%")
			where = append(where, "(h.main_ip ILIKE "+p+" OR h.extra_ips::text ILIKE "+p+" OR h.ipv6::text ILIKE "+p+")")
		}
		if h.ExternalID != "" {
			where = append(where, "h.external_id ILIKE "+arg("%"+h.ExternalID+"%"))
		}
		if h.Provisioner != "" {
			where = append(where, "h.provisioner = "+arg(h.Provisioner))
		}
		if h.ProvisionStatus != "" {
			where = append(where, "h.provision_status = "+arg(h.ProvisionStatus))
		}
	}
	if f.UpstreamFirst {
		joins += " JOIN service_instance_upstream_expiry u ON u.service_instance_id = si.id"
		where = append(where, upstreamFirstSQL)
	}
	from := " FROM service_instances si" + joins + " WHERE " + strings.Join(where, " AND ")
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, "SELECT COUNT(*)"+from, args...).Scan(&total); err != nil {
		// 线路表随交付模块建，关了交付模块的库里没有：按线路筛就是筛不到
		if !route_policy.IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "instances: 管理端列表计数失败: %v", err)
		}
		return []entity.ServiceInstance{}, 0
	}
	p, l := postgres.ClampPage(page, limit)
	args = append(args, l, (p-1)*l)
	rows, err := globals.DB.Pool.Query(ctx, "SELECT si.*"+from+" ORDER BY si.id DESC LIMIT "+itoaArg(len(args)-1)+" OFFSET "+itoaArg(len(args)), args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "instances: 管理端列表查询失败: %v", err)
		return []entity.ServiceInstance{}, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.ServiceInstance])
	if err != nil {
		hlog.CtxWarnf(ctx, "instances: 管理端列表扫描失败: %v", err)
		return []entity.ServiceInstance{}, total
	}
	return list, total
}
