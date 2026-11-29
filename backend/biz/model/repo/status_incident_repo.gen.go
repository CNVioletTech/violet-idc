// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/status_incident.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 status_incident_repo.go 文件（如果不存在）
//   2. 定义 StatusIncidentRepo 接口并嵌入 StatusIncidentRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 status_incident_repo.go 中实现该方法，接收者为 (*StatusIncidentRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type StatusIncidentRepo interface {
//       StatusIncidentRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*StatusIncidentWithRelations, error)  // 自定义方法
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

type StatusIncidentFindListReq struct {
	Page         int32   `db:"page" json:"page"`
	Limit        int32   `db:"limit" json:"limit"`
	Title        *string `db:"title" json:"title"`
	IncidentType *int32  `db:"incident_type" json:"incident_type"`
	Impact       *int32  `db:"impact" json:"impact"`
	Status       *int32  `db:"status" json:"status"`
	StartedAt    *int64  `db:"started_at" json:"started_at"`
	ResolvedAt   *int64  `db:"resolved_at" json:"resolved_at"`
}

type StatusIncidentFindListResp struct {
	List  []entity.StatusIncident `db:"list" json:"list"`
	Count int64                   `db:"count" json:"count"`
}

// StatusIncidentRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 status_incident_repo.go 中的 StatusIncidentRepo 接口
type StatusIncidentRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.StatusIncident
	FindList(ctx context.Context, req *StatusIncidentFindListReq) *StatusIncidentFindListResp
	Create(ctx context.Context, statusIncident *entity.StatusIncident) bool
	Update(ctx context.Context, statusIncident *entity.StatusIncident) bool
	Delete(ctx context.Context, id int64) bool
}

// StatusIncidentRepoImpl 仓储实现
type StatusIncidentRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *StatusIncidentRepoImpl) FindByID(ctx context.Context, id int64) *entity.StatusIncident {
	sb := pgq.Select("*").From("status_incidents")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.StatusIncident](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *StatusIncidentRepoImpl) FindList(ctx context.Context, req *StatusIncidentFindListReq) *StatusIncidentFindListResp {
	sb := pgq.Select("*").From("status_incidents")
	countSb := pgq.Select("COUNT(*)").From("status_incidents")
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.IncidentType != nil {
		sb = sb.Where(pgq.Expr("incident_type = ?", *req.IncidentType))
		countSb = countSb.Where(pgq.Expr("incident_type = ?", *req.IncidentType))
	}
	if req.Impact != nil {
		sb = sb.Where(pgq.Expr("impact = ?", *req.Impact))
		countSb = countSb.Where(pgq.Expr("impact = ?", *req.Impact))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.StartedAt != nil {
		sb = sb.Where(pgq.Expr("started_at = ?", *req.StartedAt))
		countSb = countSb.Where(pgq.Expr("started_at = ?", *req.StartedAt))
	}
	if req.ResolvedAt != nil {
		sb = sb.Where(pgq.Expr("resolved_at = ?", *req.ResolvedAt))
		countSb = countSb.Where(pgq.Expr("resolved_at = ?", *req.ResolvedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &StatusIncidentFindListResp{List: []entity.StatusIncident{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &StatusIncidentFindListResp{List: []entity.StatusIncident{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.StatusIncident](ctx, globals.DB.Pool, sb)
	if !ok {
		return &StatusIncidentFindListResp{List: []entity.StatusIncident{}, Count: total}
	}
	return &StatusIncidentFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *StatusIncidentRepoImpl) Create(ctx context.Context, statusIncident *entity.StatusIncident) bool {
	req := statusIncident
	ib := pgq.Insert("status_incidents").Columns(
		"title", "incident_type", "impact", "status", "component_ids", "updates", "started_at", "resolved_at",
	).Values(
		req.Title, req.IncidentType, req.Impact, req.Status, req.ComponentIds, req.Updates, req.StartedAt, req.ResolvedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.StatusIncident])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *StatusIncidentRepoImpl) Update(ctx context.Context, statusIncident *entity.StatusIncident) bool {
	req := statusIncident
	ub := pgq.Update("status_incidents")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("title", req.Title)
	ub = ub.Set("incident_type", req.IncidentType)
	ub = ub.Set("impact", req.Impact)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("component_ids", req.ComponentIds)
	ub = ub.Set("updates", req.Updates)
	ub = ub.Set("started_at", req.StartedAt)
	ub = ub.Set("resolved_at", req.ResolvedAt)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.StatusIncident](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *StatusIncidentRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("status_incidents")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
