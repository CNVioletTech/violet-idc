// 数据传输模板仓储层

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// ListTemplateReq 模板列表查询请求
type ListTemplateReq struct {
	Page      int32   `json:"page"`
	Limit     int32   `json:"limit"`
	Name      *string `json:"name"`
	TableName *string `json:"table_name"`
	Type      *string `json:"type"`
}

// ListTemplateResp 模板列表查询响应
type ListTemplateResp struct {
	List  []entity.DataTemplate `json:"list"`
	Count int64                 `json:"count"`
}

// DataTransferRepo 数据传输仓储接口
type DataTransferRepo interface {
	FindByID(ctx context.Context, id int64) *entity.DataTemplate
	FindList(ctx context.Context, req *ListTemplateReq) *ListTemplateResp
	Create(ctx context.Context, tpl *entity.DataTemplate) bool
	Update(ctx context.Context, tpl *entity.DataTemplate) bool
	Delete(ctx context.Context, id int64) bool
}

// DataTransferRepoImpl 仓储实现
type DataTransferRepoImpl struct{}

// NewDataTransferRepo 创建仓储实例
func NewDataTransferRepo() DataTransferRepo {
	return &DataTransferRepoImpl{}
}

var _ DataTransferRepo = (*DataTransferRepoImpl)(nil)

// FindByID 根据ID查询模板
func (r *DataTransferRepoImpl) FindByID(ctx context.Context, id int64) *entity.DataTemplate {
	sb := pgq.Select("*").From("data_templates")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.DataTemplate](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询模板列表
func (r *DataTransferRepoImpl) FindList(ctx context.Context, req *ListTemplateReq) *ListTemplateResp {
	sb := pgq.Select("*").From("data_templates")
	countSb := pgq.Select("COUNT(*)").From("data_templates")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))

	if req.Name != nil && *req.Name != "" {
		fuzzCond := postgres.FuzzWherePtr(req.Name, "name")
		sb = sb.Where(fuzzCond)
		countSb = countSb.Where(fuzzCond)
	}
	if req.TableName != nil && *req.TableName != "" {
		sb = sb.Where(pgq.Expr("table_name = ?", *req.TableName))
		countSb = countSb.Where(pgq.Expr("table_name = ?", *req.TableName))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type = ?", *req.Type))
		countSb = countSb.Where(pgq.Expr("type = ?", *req.Type))
	}

	var count int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListTemplateResp{List: []entity.DataTemplate{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&count); err != nil {
		return &ListTemplateResp{List: []entity.DataTemplate{}, Count: 0}
	}

	// 走 ClampPage：req.Limit 此前只补下界，上界不管——一次请求就能全表扫描；
	// page 也一样没有上界，(page-1)*limit 在 int32 里会溢出成负 OFFSET。
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.DataTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListTemplateResp{List: []entity.DataTemplate{}, Count: count}
	}

	return &ListTemplateResp{List: list, Count: count}
}

// Create 创建模板
func (r *DataTransferRepoImpl) Create(ctx context.Context, tpl *entity.DataTemplate) bool {
	ib := pgq.Insert("data_templates").Columns(
		"name", "table_name", "type", "columns", "filters", "sort_by",
	).Values(
		tpl.Name, tpl.TableName, tpl.Type, tpl.Columns, tpl.Filters, tpl.SortBy,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.DataTemplate])
	return err == nil
}

// Update 更新模板
func (r *DataTransferRepoImpl) Update(ctx context.Context, tpl *entity.DataTemplate) bool {
	ub := pgq.Update("data_templates")
	ub = ub.Where(pgq.Expr("id = ?", tpl.Id))
	ub = ub.Set("name", tpl.Name)
	ub = ub.Set("table_name", tpl.TableName)
	ub = ub.Set("type", tpl.Type)
	ub = ub.Set("columns", tpl.Columns)
	ub = ub.Set("filters", tpl.Filters)
	ub = ub.Set("sort_by", tpl.SortBy)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))

	_, ok := postgres.UpdateRet[entity.DataTemplate](globals.DB.Pool, ctx, ub)
	return ok
}

// Delete 软删除模板
func (r *DataTransferRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("data_templates")
	ub = ub.Where(pgq.Expr("id = ?", id))
	return postgres.SoftDelete(globals.DB.Pool, ctx, ub)
}
