// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/organization.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 organization_repo.go 文件（如果不存在）
//   2. 定义 OrganizationRepo 接口并嵌入 OrganizationRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 organization_repo.go 中实现该方法，接收者为 (*OrganizationRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OrganizationRepo interface {
//       OrganizationRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OrganizationWithRelations, error)  // 自定义方法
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

type OrganizationFindListReq struct {
	Page             int32   `db:"page" json:"page"`
	Limit            int32   `db:"limit" json:"limit"`
	ParentId         *int64  `db:"parent_id" json:"parent_id"`
	Name             *string `db:"name" json:"name"`
	FullName         *string `db:"full_name" json:"full_name"`
	OrganizationType *string `db:"organization_type" json:"organization_type"`
	LeaderId         *int64  `db:"leader_id" json:"leader_id"`
	SortNumber       *int32  `db:"sort_number" json:"sort_number"`
	Comments         *string `db:"comments" json:"comments"`
	Deleted          *bool   `db:"deleted" json:"deleted"`
	TenantId         *int64  `db:"tenant_id" json:"tenant_id"`
}

type OrganizationFindListResp struct {
	List  []entity.Organization `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// OrganizationRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 organization_repo.go 中的 OrganizationRepo 接口
type OrganizationRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Organization
	FindByCode(ctx context.Context, code string) *entity.Organization
	FindList(ctx context.Context, req *OrganizationFindListReq) *OrganizationFindListResp
	Create(ctx context.Context, organization *entity.Organization) bool
	Update(ctx context.Context, organization *entity.Organization) bool
	Delete(ctx context.Context, id int64) bool
}

// OrganizationRepoImpl 仓储实现
type OrganizationRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OrganizationRepoImpl) FindByID(ctx context.Context, id int64) *entity.Organization {
	sb := pgq.Select("*").From("organizations")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Organization](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByCode 根据 code 查询单条记录
func (r *OrganizationRepoImpl) FindByCode(ctx context.Context, code string) *entity.Organization {
	sb := pgq.Select("*").From("organizations")
	sb = sb.Where(pgq.Expr("code = ?", code))
	result, ok := postgres.Get[entity.Organization](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OrganizationRepoImpl) FindList(ctx context.Context, req *OrganizationFindListReq) *OrganizationFindListResp {
	sb := pgq.Select("*").From("organizations")
	countSb := pgq.Select("COUNT(*)").From("organizations")
	if req.ParentId != nil {
		sb = sb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
		countSb = countSb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.FullName != nil && *req.FullName != "" {
		sb = sb.Where(pgq.Expr("full_name ILIKE ?", "%"+*req.FullName+"%"))
		countSb = countSb.Where(pgq.Expr("full_name ILIKE ?", "%"+*req.FullName+"%"))
	}
	if req.OrganizationType != nil && *req.OrganizationType != "" {
		sb = sb.Where(pgq.Expr("organization_type ILIKE ?", "%"+*req.OrganizationType+"%"))
		countSb = countSb.Where(pgq.Expr("organization_type ILIKE ?", "%"+*req.OrganizationType+"%"))
	}
	if req.LeaderId != nil {
		sb = sb.Where(pgq.Expr("leader_id = ?", *req.LeaderId))
		countSb = countSb.Where(pgq.Expr("leader_id = ?", *req.LeaderId))
	}
	if req.SortNumber != nil {
		sb = sb.Where(pgq.Expr("sort_number = ?", *req.SortNumber))
		countSb = countSb.Where(pgq.Expr("sort_number = ?", *req.SortNumber))
	}
	if req.Comments != nil && *req.Comments != "" {
		sb = sb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
		countSb = countSb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
	}
	if req.Deleted != nil {
		sb = sb.Where(pgq.Expr("deleted = ?", *req.Deleted))
		countSb = countSb.Where(pgq.Expr("deleted = ?", *req.Deleted))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OrganizationFindListResp{List: []entity.Organization{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OrganizationFindListResp{List: []entity.Organization{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Organization](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OrganizationFindListResp{List: []entity.Organization{}, Count: total}
	}
	return &OrganizationFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OrganizationRepoImpl) Create(ctx context.Context, organization *entity.Organization) bool {
	req := organization
	ib := pgq.Insert("organizations").Columns(
		"parent_id", "name", "full_name", "code", "organization_type", "leader_id", "sort_number", "comments", "tenant_id",
	).Values(
		req.ParentId, req.Name, req.FullName, req.Code, req.OrganizationType, req.LeaderId, req.SortNumber, req.Comments, req.TenantId,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Organization])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OrganizationRepoImpl) Update(ctx context.Context, organization *entity.Organization) bool {
	req := organization
	ub := pgq.Update("organizations")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("parent_id", req.ParentId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("full_name", req.FullName)
	ub = ub.Set("code", req.Code)
	ub = ub.Set("organization_type", req.OrganizationType)
	ub = ub.Set("leader_id", req.LeaderId)
	ub = ub.Set("sort_number", req.SortNumber)
	ub = ub.Set("comments", req.Comments)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Organization](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OrganizationRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("organizations")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
