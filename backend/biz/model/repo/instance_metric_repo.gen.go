// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/instance_metric.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 instance_metric_repo.go 文件（如果不存在）
//   2. 定义 InstanceMetricRepo 接口并嵌入 InstanceMetricRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 instance_metric_repo.go 中实现该方法，接收者为 (*InstanceMetricRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type InstanceMetricRepo interface {
//       InstanceMetricRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*InstanceMetricWithRelations, error)  // 自定义方法
//   }

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

type InstanceMetricFindListReq struct {
	Page              int32   `db:"page" json:"page"`
	Limit             int32   `db:"limit" json:"limit"`
	ServiceInstanceId *int64  `db:"service_instance_id" json:"service_instance_id"`
	TenantId          *int64  `db:"tenant_id" json:"tenant_id"`
	CpuUsage          *string `db:"cpu_usage" json:"cpu_usage"`
	MemUsage          *string `db:"mem_usage" json:"mem_usage"`
	MemTotalMb        *int64  `db:"mem_total_mb" json:"mem_total_mb"`
	BandwidthIn       *string `db:"bandwidth_in" json:"bandwidth_in"`
	BandwidthOut      *string `db:"bandwidth_out" json:"bandwidth_out"`
	TrafficUsedGb     *string `db:"traffic_used_gb" json:"traffic_used_gb"`
	TrafficPercent    *string `db:"traffic_percent" json:"traffic_percent"`
	Granularity       *string `db:"granularity" json:"granularity"`
	CollectedAt       *int64  `db:"collected_at" json:"collected_at"`
}

type InstanceMetricFindListResp struct {
	List  []entity.InstanceMetric `db:"list" json:"list"`
	Count int64                   `db:"count" json:"count"`
}

// InstanceMetricRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 instance_metric_repo.go 中的 InstanceMetricRepo 接口
type InstanceMetricRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.InstanceMetric
	FindList(ctx context.Context, req *InstanceMetricFindListReq) *InstanceMetricFindListResp
	Create(ctx context.Context, instanceMetric *entity.InstanceMetric) bool
	Update(ctx context.Context, instanceMetric *entity.InstanceMetric) bool
	Delete(ctx context.Context, id int64) bool
}

// InstanceMetricRepoImpl 仓储实现
type InstanceMetricRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *InstanceMetricRepoImpl) FindByID(ctx context.Context, id int64) *entity.InstanceMetric {
	sb := pgq.Select("*").From("instance_metrics")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.InstanceMetric](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *InstanceMetricRepoImpl) FindList(ctx context.Context, req *InstanceMetricFindListReq) *InstanceMetricFindListResp {
	sb := pgq.Select("*").From("instance_metrics")
	countSb := pgq.Select("COUNT(*)").From("instance_metrics")
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.CpuUsage != nil && *req.CpuUsage != "" {
		sb = sb.Where(pgq.Expr("cpu_usage::text ILIKE ?", "%"+*req.CpuUsage+"%"))
		countSb = countSb.Where(pgq.Expr("cpu_usage::text ILIKE ?", "%"+*req.CpuUsage+"%"))
	}
	if req.MemUsage != nil && *req.MemUsage != "" {
		sb = sb.Where(pgq.Expr("mem_usage::text ILIKE ?", "%"+*req.MemUsage+"%"))
		countSb = countSb.Where(pgq.Expr("mem_usage::text ILIKE ?", "%"+*req.MemUsage+"%"))
	}
	if req.MemTotalMb != nil {
		sb = sb.Where(pgq.Expr("mem_total_mb = ?", *req.MemTotalMb))
		countSb = countSb.Where(pgq.Expr("mem_total_mb = ?", *req.MemTotalMb))
	}
	if req.BandwidthIn != nil && *req.BandwidthIn != "" {
		sb = sb.Where(pgq.Expr("bandwidth_in::text ILIKE ?", "%"+*req.BandwidthIn+"%"))
		countSb = countSb.Where(pgq.Expr("bandwidth_in::text ILIKE ?", "%"+*req.BandwidthIn+"%"))
	}
	if req.BandwidthOut != nil && *req.BandwidthOut != "" {
		sb = sb.Where(pgq.Expr("bandwidth_out::text ILIKE ?", "%"+*req.BandwidthOut+"%"))
		countSb = countSb.Where(pgq.Expr("bandwidth_out::text ILIKE ?", "%"+*req.BandwidthOut+"%"))
	}
	if req.TrafficUsedGb != nil && *req.TrafficUsedGb != "" {
		sb = sb.Where(pgq.Expr("traffic_used_gb::text ILIKE ?", "%"+*req.TrafficUsedGb+"%"))
		countSb = countSb.Where(pgq.Expr("traffic_used_gb::text ILIKE ?", "%"+*req.TrafficUsedGb+"%"))
	}
	if req.TrafficPercent != nil && *req.TrafficPercent != "" {
		sb = sb.Where(pgq.Expr("traffic_percent::text ILIKE ?", "%"+*req.TrafficPercent+"%"))
		countSb = countSb.Where(pgq.Expr("traffic_percent::text ILIKE ?", "%"+*req.TrafficPercent+"%"))
	}
	if req.Granularity != nil && *req.Granularity != "" {
		sb = sb.Where(pgq.Expr("granularity ILIKE ?", "%"+*req.Granularity+"%"))
		countSb = countSb.Where(pgq.Expr("granularity ILIKE ?", "%"+*req.Granularity+"%"))
	}
	if req.CollectedAt != nil {
		sb = sb.Where(pgq.Expr("collected_at = ?", *req.CollectedAt))
		countSb = countSb.Where(pgq.Expr("collected_at = ?", *req.CollectedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &InstanceMetricFindListResp{List: []entity.InstanceMetric{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &InstanceMetricFindListResp{List: []entity.InstanceMetric{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.InstanceMetric](ctx, globals.DB.Pool, sb)
	if !ok {
		return &InstanceMetricFindListResp{List: []entity.InstanceMetric{}, Count: total}
	}
	return &InstanceMetricFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *InstanceMetricRepoImpl) Create(ctx context.Context, instanceMetric *entity.InstanceMetric) bool {
	req := instanceMetric
	ib := pgq.Insert("instance_metrics").Columns(
		"service_instance_id", "tenant_id", "cpu_usage", "mem_usage", "mem_total_mb", "bandwidth_in", "bandwidth_out", "traffic_used_gb", "traffic_percent", "granularity", "collected_at",
	).Values(
		req.ServiceInstanceId, req.TenantId, req.CpuUsage, req.MemUsage, req.MemTotalMb, req.BandwidthIn, req.BandwidthOut, req.TrafficUsedGb, req.TrafficPercent, req.Granularity, req.CollectedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.InstanceMetric])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *InstanceMetricRepoImpl) Update(ctx context.Context, instanceMetric *entity.InstanceMetric) bool {
	req := instanceMetric
	ub := pgq.Update("instance_metrics")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("cpu_usage", req.CpuUsage)
	ub = ub.Set("mem_usage", req.MemUsage)
	ub = ub.Set("mem_total_mb", req.MemTotalMb)
	ub = ub.Set("bandwidth_in", req.BandwidthIn)
	ub = ub.Set("bandwidth_out", req.BandwidthOut)
	ub = ub.Set("traffic_used_gb", req.TrafficUsedGb)
	ub = ub.Set("traffic_percent", req.TrafficPercent)
	ub = ub.Set("granularity", req.Granularity)
	ub = ub.Set("collected_at", req.CollectedAt)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.InstanceMetric](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *InstanceMetricRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("instance_metrics")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
