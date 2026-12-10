// Package route_policy 线路（后台改造第三步一期）在下单、购物车、续费、升级、出账里的判定。
//
// 和 zone_policy 一样单独成包：订单、购物车、实例、计价、出账引擎都要调它，这个包只依赖
// globals / entity / edition / code，不会把线路管理（route_service）的其它依赖带进下单链路，也不会成环。
//
// 一期的边界（改之前先看任务单）：
//   - 开通位置不变：开通仍按商品的开通参数走。线路只决定「能不能买、买的是哪条」，
//     唯一的例外是把线路的上游参数注入商品的同名规格（魔方 V10 的 line_id / data_center_id），
//     这些规格本来就是客户在规格里选、按 spec_map 转给上游的，注入只是替客户选好。
//   - 没勾线路的商品（product_routes 一行都没有）走老路径，本包对它们一律返回「不涉及」。
//   - 表还没建（关了自动迁移的环境升级后没跑迁移）时一律按「没有线路」处理，老流程照常。
package route_policy

import (
	"context"
	"errors"
	"strconv"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Info 一条线路连同它所在可用区、地域的信息。
type Info struct {
	ID       int64
	ZoneID   int64
	RegionID int64

	Name       string
	Code       string
	Subtitle   string
	ZoneName   string
	RegionName string

	BusinessLines  []string
	UpstreamParams map[string]string
	UpstreamLabels map[string]string

	ShowFront    bool
	AllowNew     bool
	AllowUpgrade bool
	AllowRenew   bool
	Visibility   int16
	RetainDays   *int32
	SortOrder    int32
	Status       int16
	Deleted      bool

	// 可用区 / 地域的状态（resource_domains.status：1 可用 2 维护 3 下线；行被删了按 0）
	ZoneStatus   int16
	RegionStatus int16
	// ZoneStorefront 可用区前台状态 visible / sold_out / hidden（没有设置行按 visible）
	ZoneStorefront string
	// ZoneEndpointID 可用区绑定的接入点（0 = 没绑）
	ZoneEndpointID    int64
	ZoneEndpointTitle string
}

// IsUndefinedTable 表还没建（42P01）。
func IsUndefinedTable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42P01"
}

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

// infoCols 线路 + 可用区 + 地域 + 可用区设置 + 接入点名称。可用区 / 地域被删时 status 按 0。
const infoCols = `r.id, r.zone_id, COALESCE(z.parent_id, 0), r.name, r.code, r.subtitle,
	COALESCE(z.name, ''), COALESCE(g.name, ''),
	r.business_lines::text, r.upstream_params::text, r.upstream_labels::text,
	r.show_front, r.allow_new, r.allow_upgrade, r.allow_renew, r.visibility, r.retain_days, r.sort_order, r.status,
	r.deleted_at IS NOT NULL,
	CASE WHEN z.deleted_at IS NULL THEN COALESCE(z.status, 0) ELSE 0 END,
	CASE WHEN g.deleted_at IS NULL THEN COALESCE(g.status, 0) ELSE 0 END,
	COALESCE(zs.storefront_status, 'visible'), COALESCE(zs.endpoint_id, 0), COALESCE(pe.title, '')`

const infoFrom = ` FROM routes r
	LEFT JOIN resource_domains z ON z.id = r.zone_id
	LEFT JOIN resource_domains g ON g.id = z.parent_id
	LEFT JOIN zone_settings zs ON zs.zone_id = r.zone_id
	LEFT JOIN provisioner_endpoints pe ON pe.id = zs.endpoint_id`

func scanInfo(row pgx.Row) (*Info, error) {
	var (
		in                    Info
		lines, params, labels string
		retain                *int32
	)
	if err := row.Scan(&in.ID, &in.ZoneID, &in.RegionID, &in.Name, &in.Code, &in.Subtitle,
		&in.ZoneName, &in.RegionName, &lines, &params, &labels,
		&in.ShowFront, &in.AllowNew, &in.AllowUpgrade, &in.AllowRenew, &in.Visibility, &retain, &in.SortOrder, &in.Status,
		&in.Deleted, &in.ZoneStatus, &in.RegionStatus, &in.ZoneStorefront, &in.ZoneEndpointID, &in.ZoneEndpointTitle); err != nil {
		return nil, err
	}
	in.RetainDays = retain
	in.BusinessLines = []string{}
	_ = sonic.UnmarshalString(lines, &in.BusinessLines)
	in.UpstreamParams = map[string]string{}
	_ = sonic.UnmarshalString(params, &in.UpstreamParams)
	in.UpstreamLabels = map[string]string{}
	_ = sonic.UnmarshalString(labels, &in.UpstreamLabels)
	if in.BusinessLines == nil {
		in.BusinessLines = []string{}
	}
	if in.UpstreamParams == nil {
		in.UpstreamParams = map[string]string{}
	}
	if in.UpstreamLabels == nil {
		in.UpstreamLabels = map[string]string{}
	}
	return &in, nil
}

// Load 读一条线路（含已删除的，Deleted 为 true；展示历史订单 / 实例时还要它的名字）。
// 不存在返回 (nil, nil)。
func Load(ctx context.Context, id int64) (*Info, error) {
	if id <= 0 || !dbReady() {
		return nil, nil
	}
	in, err := scanInfo(globals.DB.Pool.QueryRow(ctx, `SELECT `+infoCols+infoFrom+` WHERE r.id = $1`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || IsUndefinedTable(err) {
			return nil, nil
		}
		return nil, err
	}
	return in, nil
}

// LoadMany 批量读线路（含已删除的）。读失败返回空表并记日志（只用于展示）。
func LoadMany(ctx context.Context, ids []int64) map[int64]*Info {
	out := map[int64]*Info{}
	ids = uniquePositive(ids)
	if len(ids) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+infoCols+infoFrom+` WHERE r.id = ANY($1)`, ids)
	if err != nil {
		if !IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "route_policy: 批量读线路失败: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		if in, err := scanInfo(rows); err == nil {
			out[in.ID] = in
		}
	}
	return out
}

// ProductRoutes 商品勾选的、没删除的线路（按勾选时的排序）。商品一条都没勾返回空切片。
// 表还没建按「没勾」处理；其它读库错误原样返回（下单时宁可失败也不能当成老商品放过去）。
func ProductRoutes(ctx context.Context, productID int64) ([]*Info, error) {
	if productID <= 0 || !dbReady() {
		return nil, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+infoCols+infoFrom+`
		JOIN product_routes pr ON pr.route_id = r.id
		WHERE pr.product_id = $1 AND r.deleted_at IS NULL
		ORDER BY pr.sort_order, r.sort_order, r.id`, productID)
	if err != nil {
		if IsUndefinedTable(err) {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []*Info
	for rows.Next() {
		in, err := scanInfo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// InstanceRouteID 实例归的线路（没归为 0）。表没建 / 读不到按 0。
func InstanceRouteID(ctx context.Context, instanceID int64) int64 {
	if instanceID <= 0 || !dbReady() {
		return 0
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT route_id FROM service_instance_routes WHERE service_instance_id = $1`, instanceID).Scan(&id); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && !IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "route_policy: 读实例 %d 的线路失败: %v", instanceID, err)
		}
		return 0
	}
	return id
}

// InstanceRouteIDs 批量：实例 → 线路（没归的不在表里）。
func InstanceRouteIDs(ctx context.Context, instanceIDs []int64) map[int64]int64 {
	out := map[int64]int64{}
	instanceIDs = uniquePositive(instanceIDs)
	if len(instanceIDs) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT service_instance_id, route_id FROM service_instance_routes WHERE service_instance_id = ANY($1)`, instanceIDs)
	if err != nil {
		if !IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "route_policy: 批量读实例线路失败: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var si, r int64
		if rows.Scan(&si, &r) == nil {
			out[si] = r
		}
	}
	return out
}

// InstanceRoute 实例归的线路（已删除的线路按「没归」处理：删线路要求没有未终止实例，
// 剩下的只有已终止实例，不再受开关约束）。
func InstanceRoute(ctx context.Context, instanceID int64) *Info {
	id := InstanceRouteID(ctx, instanceID)
	if id <= 0 {
		return nil
	}
	in, err := Load(ctx, id)
	if err != nil {
		hlog.CtxWarnf(ctx, "route_policy: 读线路 %d 失败: %v", id, err)
		return nil
	}
	if in == nil || in.Deleted {
		return nil
	}
	return in
}

// RecordInstanceRoute 开通时把订单项上的线路记到实例上（幂等；已经有就不覆盖）。
func RecordInstanceRoute(ctx context.Context, instanceID, routeID, zoneID int64, source string) error {
	if instanceID <= 0 || routeID <= 0 || !dbReady() {
		return nil
	}
	_, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id, source)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (service_instance_id) DO NOTHING`, instanceID, routeID, zoneID, source)
	return err
}

func uniquePositive(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Int64Of jsonb 里取出来的数字（float64 / json.Number / string / int）转 int64。
func Int64Of(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case interface{ Int64() (int64, error) }:
		i, _ := n.Int64()
		return i
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	}
	return 0
}

// RouteIDFromSpecs 订单项 / 购物车规格里的 _route_id。
func RouteIDFromSpecs(specs any) int64 {
	m, ok := specs.(map[string]any)
	if !ok {
		return 0
	}
	return Int64Of(m[SpecKeyRoute])
}

// 规格快照里服务端自己写的内部键（以 _ 开头，客户传进来的同名键在白名单校验时就被剔掉）。
const (
	SpecKeyRoute  = "_route_id"
	SpecKeyDomain = "_domain_id"
)

// HasRoutes 商品勾了可售线路没有（只看有没有勾，不管线路状态）。读库出错按「有」处理：
// 调用方据此把可用区实名检查挪到线路判定之后，而线路判定读不到会拒单，不会把勾了线路的商品当老商品放过去。
func HasRoutes(ctx context.Context, productID int64) bool {
	if productID <= 0 || !dbReady() {
		return false
	}
	var ok bool
	err := globals.DB.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM product_routes pr JOIN routes r ON r.id = pr.route_id
		WHERE pr.product_id = $1 AND r.deleted_at IS NULL)`, productID).Scan(&ok)
	if err != nil {
		if IsUndefinedTable(err) {
			return false
		}
		hlog.CtxWarnf(ctx, "route_policy: 查商品 %d 是否勾了线路失败，按勾了处理: %v", productID, err)
		return true
	}
	return ok
}
