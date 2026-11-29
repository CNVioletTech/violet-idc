// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/resource_domain.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 resource_domain_repo.go 文件（如果不存在）
//   2. 定义 ResourceDomainRepo 接口并嵌入 ResourceDomainRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 resource_domain_repo.go 中实现该方法，接收者为 (*ResourceDomainRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ResourceDomainRepo interface {
//       ResourceDomainRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ResourceDomainWithRelations, error)  // 自定义方法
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

type ResourceDomainFindListReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	ParentId  *int64  `db:"parent_id" json:"parent_id"`
	Name      *string `db:"name" json:"name"`
	Type      *string `db:"type" json:"type"`
	Country   *string `db:"country" json:"country"`
	City      *string `db:"city" json:"city"`
	Provider  *string `db:"provider" json:"provider"`
	Endpoint  *string `db:"endpoint" json:"endpoint"`
	SortOrder *int32  `db:"sort_order" json:"sort_order"`
	Status    *int32  `db:"status" json:"status"`
}

type ResourceDomainFindListResp struct {
	List  []entity.ResourceDomain `db:"list" json:"list"`
	Count int64                   `db:"count" json:"count"`
}

// ResourceDomainRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 resource_domain_repo.go 中的 ResourceDomainRepo 接口
type ResourceDomainRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ResourceDomain
	FindByCode(ctx context.Context, code string) *entity.ResourceDomain
	FindList(ctx context.Context, req *ResourceDomainFindListReq) *ResourceDomainFindListResp
	Create(ctx context.Context, resourceDomain *entity.ResourceDomain) bool
	Update(ctx context.Context, resourceDomain *entity.ResourceDomain) bool
	Delete(ctx context.Context, id int64) bool
}

// ResourceDomainRepoImpl 仓储实现
type ResourceDomainRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ResourceDomainRepoImpl) FindByID(ctx context.Context, id int64) *entity.ResourceDomain {
	sb := pgq.Select("*").From("resource_domains")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.ResourceDomain](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByCode 根据 code 查询单条记录
func (r *ResourceDomainRepoImpl) FindByCode(ctx context.Context, code string) *entity.ResourceDomain {
	sb := pgq.Select("*").From("resource_domains")
	sb = sb.Where(pgq.Expr("code = ?", code))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.ResourceDomain](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ResourceDomainRepoImpl) FindList(ctx context.Context, req *ResourceDomainFindListReq) *ResourceDomainFindListResp {
	sb := pgq.Select("*").From("resource_domains")
	countSb := pgq.Select("COUNT(*)").From("resource_domains")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.ParentId != nil {
		sb = sb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
		countSb = countSb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Country != nil && *req.Country != "" {
		sb = sb.Where(pgq.Expr("country ILIKE ?", "%"+*req.Country+"%"))
		countSb = countSb.Where(pgq.Expr("country ILIKE ?", "%"+*req.Country+"%"))
	}
	if req.City != nil && *req.City != "" {
		sb = sb.Where(pgq.Expr("city ILIKE ?", "%"+*req.City+"%"))
		countSb = countSb.Where(pgq.Expr("city ILIKE ?", "%"+*req.City+"%"))
	}
	if req.Provider != nil && *req.Provider != "" {
		sb = sb.Where(pgq.Expr("provider ILIKE ?", "%"+*req.Provider+"%"))
		countSb = countSb.Where(pgq.Expr("provider ILIKE ?", "%"+*req.Provider+"%"))
	}
	if req.Endpoint != nil && *req.Endpoint != "" {
		sb = sb.Where(pgq.Expr("endpoint ILIKE ?", "%"+*req.Endpoint+"%"))
		countSb = countSb.Where(pgq.Expr("endpoint ILIKE ?", "%"+*req.Endpoint+"%"))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ResourceDomainFindListResp{List: []entity.ResourceDomain{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ResourceDomainFindListResp{List: []entity.ResourceDomain{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ResourceDomain](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ResourceDomainFindListResp{List: []entity.ResourceDomain{}, Count: total}
	}
	return &ResourceDomainFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ResourceDomainRepoImpl) Create(ctx context.Context, resourceDomain *entity.ResourceDomain) bool {
	req := resourceDomain
	ib := pgq.Insert("resource_domains").Columns(
		"parent_id", "code", "name", "type", "country", "city", "provider", "endpoint", "features", "sort_order", "status",
	).Values(
		req.ParentId, req.Code, req.Name, req.Type, req.Country, req.City, req.Provider, req.Endpoint, req.Features, req.SortOrder, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ResourceDomain])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ResourceDomainRepoImpl) Update(ctx context.Context, resourceDomain *entity.ResourceDomain) bool {
	req := resourceDomain
	ub := pgq.Update("resource_domains")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("parent_id", req.ParentId)
	ub = ub.Set("code", req.Code)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("country", req.Country)
	ub = ub.Set("city", req.City)
	ub = ub.Set("provider", req.Provider)
	ub = ub.Set("endpoint", req.Endpoint)
	ub = ub.Set("features", req.Features)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ResourceDomain](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ResourceDomainRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("resource_domains")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
