// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/tenant_health_score.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 tenant_health_score_repo.go 文件（如果不存在）
//   2. 定义 TenantHealthScoreRepo 接口并嵌入 TenantHealthScoreRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 tenant_health_score_repo.go 中实现该方法，接收者为 (*TenantHealthScoreRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TenantHealthScoreRepo interface {
//       TenantHealthScoreRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TenantHealthScoreWithRelations, error)  // 自定义方法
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

type TenantHealthScoreFindListReq struct {
	Page       int32   `db:"page" json:"page"`
	Limit      int32   `db:"limit" json:"limit"`
	TenantId   *int64  `db:"tenant_id" json:"tenant_id"`
	Score      *int32  `db:"score" json:"score"`
	RiskLevel  *int32  `db:"risk_level" json:"risk_level"`
	Suggestion *string `db:"suggestion" json:"suggestion"`
	ComputedOn *string `db:"computed_on" json:"computed_on"`
}

type TenantHealthScoreFindListResp struct {
	List  []entity.TenantHealthScore `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// TenantHealthScoreRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 tenant_health_score_repo.go 中的 TenantHealthScoreRepo 接口
type TenantHealthScoreRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.TenantHealthScore
	FindList(ctx context.Context, req *TenantHealthScoreFindListReq) *TenantHealthScoreFindListResp
	Create(ctx context.Context, tenantHealthScore *entity.TenantHealthScore) bool
	Update(ctx context.Context, tenantHealthScore *entity.TenantHealthScore) bool
	Delete(ctx context.Context, id int64) bool
}

// TenantHealthScoreRepoImpl 仓储实现
type TenantHealthScoreRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TenantHealthScoreRepoImpl) FindByID(ctx context.Context, id int64) *entity.TenantHealthScore {
	sb := pgq.Select("*").From("tenant_health_scores")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.TenantHealthScore](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TenantHealthScoreRepoImpl) FindList(ctx context.Context, req *TenantHealthScoreFindListReq) *TenantHealthScoreFindListResp {
	sb := pgq.Select("*").From("tenant_health_scores")
	countSb := pgq.Select("COUNT(*)").From("tenant_health_scores")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Score != nil {
		sb = sb.Where(pgq.Expr("score = ?", *req.Score))
		countSb = countSb.Where(pgq.Expr("score = ?", *req.Score))
	}
	if req.RiskLevel != nil {
		sb = sb.Where(pgq.Expr("risk_level = ?", *req.RiskLevel))
		countSb = countSb.Where(pgq.Expr("risk_level = ?", *req.RiskLevel))
	}
	if req.Suggestion != nil && *req.Suggestion != "" {
		sb = sb.Where(pgq.Expr("suggestion ILIKE ?", "%"+*req.Suggestion+"%"))
		countSb = countSb.Where(pgq.Expr("suggestion ILIKE ?", "%"+*req.Suggestion+"%"))
	}
	if req.ComputedOn != nil && *req.ComputedOn != "" {
		sb = sb.Where(pgq.Expr("computed_on ILIKE ?", "%"+*req.ComputedOn+"%"))
		countSb = countSb.Where(pgq.Expr("computed_on ILIKE ?", "%"+*req.ComputedOn+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TenantHealthScoreFindListResp{List: []entity.TenantHealthScore{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TenantHealthScoreFindListResp{List: []entity.TenantHealthScore{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TenantHealthScore](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TenantHealthScoreFindListResp{List: []entity.TenantHealthScore{}, Count: total}
	}
	return &TenantHealthScoreFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TenantHealthScoreRepoImpl) Create(ctx context.Context, tenantHealthScore *entity.TenantHealthScore) bool {
	req := tenantHealthScore
	ib := pgq.Insert("tenant_health_scores").Columns(
		"tenant_id", "score", "risk_level", "factors", "suggestion", "computed_on",
	).Values(
		req.TenantId, req.Score, req.RiskLevel, req.Factors, req.Suggestion, req.ComputedOn,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.TenantHealthScore])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TenantHealthScoreRepoImpl) Update(ctx context.Context, tenantHealthScore *entity.TenantHealthScore) bool {
	req := tenantHealthScore
	ub := pgq.Update("tenant_health_scores")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("score", req.Score)
	ub = ub.Set("risk_level", req.RiskLevel)
	ub = ub.Set("factors", req.Factors)
	ub = ub.Set("suggestion", req.Suggestion)
	ub = ub.Set("computed_on", req.ComputedOn)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.TenantHealthScore](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TenantHealthScoreRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("tenant_health_scores")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
