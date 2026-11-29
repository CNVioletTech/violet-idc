// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/data_template.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 data_template_repo.go 文件（如果不存在）
//   2. 定义 DataTemplateRepo 接口并嵌入 DataTemplateRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 data_template_repo.go 中实现该方法，接收者为 (*DataTemplateRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type DataTemplateRepo interface {
//       DataTemplateRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*DataTemplateWithRelations, error)  // 自定义方法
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

type DataTemplateFindListReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	Name      *string `db:"name" json:"name"`
	TableName *string `db:"table_name" json:"table_name"`
	Type      *string `db:"type" json:"type"`
	SortBy    *string `db:"sort_by" json:"sort_by"`
}

type DataTemplateFindListResp struct {
	List  []entity.DataTemplate `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// DataTemplateRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 data_template_repo.go 中的 DataTemplateRepo 接口
type DataTemplateRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.DataTemplate
	FindList(ctx context.Context, req *DataTemplateFindListReq) *DataTemplateFindListResp
	Create(ctx context.Context, dataTemplate *entity.DataTemplate) bool
	Update(ctx context.Context, dataTemplate *entity.DataTemplate) bool
	Delete(ctx context.Context, id int64) bool
}

// DataTemplateRepoImpl 仓储实现
type DataTemplateRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *DataTemplateRepoImpl) FindByID(ctx context.Context, id int64) *entity.DataTemplate {
	sb := pgq.Select("*").From("data_templates")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.DataTemplate](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *DataTemplateRepoImpl) FindList(ctx context.Context, req *DataTemplateFindListReq) *DataTemplateFindListResp {
	sb := pgq.Select("*").From("data_templates")
	countSb := pgq.Select("COUNT(*)").From("data_templates")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.TableName != nil && *req.TableName != "" {
		sb = sb.Where(pgq.Expr("table_name ILIKE ?", "%"+*req.TableName+"%"))
		countSb = countSb.Where(pgq.Expr("table_name ILIKE ?", "%"+*req.TableName+"%"))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.SortBy != nil && *req.SortBy != "" {
		sb = sb.Where(pgq.Expr("sort_by ILIKE ?", "%"+*req.SortBy+"%"))
		countSb = countSb.Where(pgq.Expr("sort_by ILIKE ?", "%"+*req.SortBy+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &DataTemplateFindListResp{List: []entity.DataTemplate{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &DataTemplateFindListResp{List: []entity.DataTemplate{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.DataTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return &DataTemplateFindListResp{List: []entity.DataTemplate{}, Count: total}
	}
	return &DataTemplateFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *DataTemplateRepoImpl) Create(ctx context.Context, dataTemplate *entity.DataTemplate) bool {
	req := dataTemplate
	ib := pgq.Insert("data_templates").Columns(
		"name", "table_name", "type", "columns", "filters", "sort_by",
	).Values(
		req.Name, req.TableName, req.Type, req.Columns, req.Filters, req.SortBy,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.DataTemplate])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *DataTemplateRepoImpl) Update(ctx context.Context, dataTemplate *entity.DataTemplate) bool {
	req := dataTemplate
	ub := pgq.Update("data_templates")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("name", req.Name)
	ub = ub.Set("table_name", req.TableName)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("columns", req.Columns)
	ub = ub.Set("filters", req.Filters)
	ub = ub.Set("sort_by", req.SortBy)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.DataTemplate](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *DataTemplateRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("data_templates")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
