// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/optimization_advice.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 optimization_advice_repo.go 文件（如果不存在）
//   2. 定义 OptimizationAdviceRepo 接口并嵌入 OptimizationAdviceRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 optimization_advice_repo.go 中实现该方法，接收者为 (*OptimizationAdviceRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OptimizationAdviceRepo interface {
//       OptimizationAdviceRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OptimizationAdviceWithRelations, error)  // 自定义方法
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

type OptimizationAdviceFindListReq struct {
	Page              int32   `db:"page" json:"page"`
	Limit             int32   `db:"limit" json:"limit"`
	TenantId          *int64  `db:"tenant_id" json:"tenant_id"`
	ServiceInstanceId *int64  `db:"service_instance_id" json:"service_instance_id"`
	Type              *string `db:"type" json:"type"`
	Severity          *int32  `db:"severity" json:"severity"`
	Title             *string `db:"title" json:"title"`
	Detail            *string `db:"detail" json:"detail"`
	EstimatedSaving   *string `db:"estimated_saving" json:"estimated_saving"`
	EstimatedRevenue  *string `db:"estimated_revenue" json:"estimated_revenue"`
	Status            *int32  `db:"status" json:"status"`
}

type OptimizationAdviceFindListResp struct {
	List  []entity.OptimizationAdvice `db:"list" json:"list"`
	Count int64                       `db:"count" json:"count"`
}

// OptimizationAdviceRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 optimization_advice_repo.go 中的 OptimizationAdviceRepo 接口
type OptimizationAdviceRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.OptimizationAdvice
	FindList(ctx context.Context, req *OptimizationAdviceFindListReq) *OptimizationAdviceFindListResp
	Create(ctx context.Context, optimizationAdvice *entity.OptimizationAdvice) bool
	Update(ctx context.Context, optimizationAdvice *entity.OptimizationAdvice) bool
	Delete(ctx context.Context, id int64) bool
}

// OptimizationAdviceRepoImpl 仓储实现
type OptimizationAdviceRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OptimizationAdviceRepoImpl) FindByID(ctx context.Context, id int64) *entity.OptimizationAdvice {
	sb := pgq.Select("*").From("optimization_advices")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OptimizationAdvice](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OptimizationAdviceRepoImpl) FindList(ctx context.Context, req *OptimizationAdviceFindListReq) *OptimizationAdviceFindListResp {
	sb := pgq.Select("*").From("optimization_advices")
	countSb := pgq.Select("COUNT(*)").From("optimization_advices")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Severity != nil {
		sb = sb.Where(pgq.Expr("severity = ?", *req.Severity))
		countSb = countSb.Where(pgq.Expr("severity = ?", *req.Severity))
	}
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.Detail != nil && *req.Detail != "" {
		sb = sb.Where(pgq.Expr("detail ILIKE ?", "%"+*req.Detail+"%"))
		countSb = countSb.Where(pgq.Expr("detail ILIKE ?", "%"+*req.Detail+"%"))
	}
	if req.EstimatedSaving != nil && *req.EstimatedSaving != "" {
		sb = sb.Where(pgq.Expr("estimated_saving::text ILIKE ?", "%"+*req.EstimatedSaving+"%"))
		countSb = countSb.Where(pgq.Expr("estimated_saving::text ILIKE ?", "%"+*req.EstimatedSaving+"%"))
	}
	if req.EstimatedRevenue != nil && *req.EstimatedRevenue != "" {
		sb = sb.Where(pgq.Expr("estimated_revenue::text ILIKE ?", "%"+*req.EstimatedRevenue+"%"))
		countSb = countSb.Where(pgq.Expr("estimated_revenue::text ILIKE ?", "%"+*req.EstimatedRevenue+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OptimizationAdviceFindListResp{List: []entity.OptimizationAdvice{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OptimizationAdviceFindListResp{List: []entity.OptimizationAdvice{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OptimizationAdvice](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OptimizationAdviceFindListResp{List: []entity.OptimizationAdvice{}, Count: total}
	}
	return &OptimizationAdviceFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OptimizationAdviceRepoImpl) Create(ctx context.Context, optimizationAdvice *entity.OptimizationAdvice) bool {
	req := optimizationAdvice
	ib := pgq.Insert("optimization_advices").Columns(
		"tenant_id", "service_instance_id", "type", "severity", "title", "detail", "evidence", "estimated_saving", "estimated_revenue", "status",
	).Values(
		req.TenantId, req.ServiceInstanceId, req.Type, req.Severity, req.Title, req.Detail, req.Evidence, req.EstimatedSaving, req.EstimatedRevenue, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OptimizationAdvice])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OptimizationAdviceRepoImpl) Update(ctx context.Context, optimizationAdvice *entity.OptimizationAdvice) bool {
	req := optimizationAdvice
	ub := pgq.Update("optimization_advices")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("severity", req.Severity)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("detail", req.Detail)
	ub = ub.Set("evidence", req.Evidence)
	ub = ub.Set("estimated_saving", req.EstimatedSaving)
	ub = ub.Set("estimated_revenue", req.EstimatedRevenue)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OptimizationAdvice](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OptimizationAdviceRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("optimization_advices")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
