// 资源管理聚合仓储 — 组合 ResourceDomain / ResourcePool / ResourceInstance 三个底层仓储
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// ============ 入参/出参类型 ============

// ListResourceDomainReq 管理端资源域列表请求
type ListResourceDomainReq struct {
	Status *int32 `db:"status" json:"status"`
}

// ListResourceDomainResp 管理端资源域列表响应
type ListResourceDomainResp struct {
	List  []entity.ResourceDomain `db:"list" json:"list"`
	Count int64                   `db:"count" json:"count"`
}

// ListPublicResourceDomainReq 用户端可用资源域列表请求
type ListPublicResourceDomainReq struct {
	Region *string `db:"region" json:"region"`
}

// ListResourcePoolReq 资源池列表请求
type ListResourcePoolReq struct {
	Page         int32   `db:"page" json:"page"`
	Limit        int32   `db:"limit" json:"limit"`
	DomainId     *int64  `db:"domain_id" json:"domain_id"`
	ResourceType *string `db:"resource_type" json:"resource_type"`
	Status       *int32  `db:"status" json:"status"`
	Name         *string `db:"name" json:"name"`
}

// ResourcePoolWithCapacity 资源池及计算后的可用容量
type ResourcePoolWithCapacity struct {
	entity.ResourcePool
	AvailableCapacity int    `db:"available_capacity" json:"available_capacity"`
	DomainName        string `db:"domain_name" json:"domain_name"`
}

// ListResourcePoolResp 资源池列表响应
type ListResourcePoolResp struct {
	List  []ResourcePoolWithCapacity `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// ListResourceInstanceReq 资源实例列表请求
type ListResourceInstanceReq struct {
	PoolId int64   `db:"pool_id" json:"pool_id"`
	Page   int32   `db:"page" json:"page"`
	Limit  int32   `db:"limit" json:"limit"`
	Status *int32  `db:"status" json:"status"`
	Name   *string `db:"name" json:"name"`
}

// ListResourceInstanceResp 资源实例列表响应
type ListResourceInstanceResp struct {
	List  []entity.ResourceInstance `db:"list" json:"list"`
	Count int64                     `db:"count" json:"count"`
}

// ============ 接口定义 ============

// ResourceRepo 是资源管理的聚合仓储接口
type ResourceRepo interface {
	// 资源域 (Domain)
	ListResourceDomain(ctx context.Context, req *ListResourceDomainReq) *ListResourceDomainResp
	ListPublicResourceDomain(ctx context.Context, req *ListPublicResourceDomainReq) *ListResourceDomainResp
	CreateResourceDomain(ctx context.Context, e *entity.ResourceDomain) bool
	UpdateResourceDomain(ctx context.Context, e *entity.ResourceDomain) bool
	DeleteResourceDomain(ctx context.Context, id int64) bool
	FindResourceDomainByID(ctx context.Context, id int64) *entity.ResourceDomain
	FindResourceDomainByCode(ctx context.Context, code string) *entity.ResourceDomain
	CountResourceDomainByParent(ctx context.Context, parentID int64) int64

	// 资源池 (Pool)
	ListResourcePool(ctx context.Context, req *ListResourcePoolReq) *ListResourcePoolResp
	CreateResourcePool(ctx context.Context, e *entity.ResourcePool) bool
	UpdateResourcePool(ctx context.Context, e *entity.ResourcePool) bool
	DeleteResourcePool(ctx context.Context, id int64) bool
	FindResourcePoolByID(ctx context.Context, id int64) *entity.ResourcePool
	CountResourcePoolByDomain(ctx context.Context, domainID int64) int64

	// 资源实例 (Instance)
	ListResourceInstance(ctx context.Context, req *ListResourceInstanceReq) *ListResourceInstanceResp
	CreateResourceInstance(ctx context.Context, e *entity.ResourceInstance) bool
	UpdateResourceInstance(ctx context.Context, e *entity.ResourceInstance) bool
	DeleteResourceInstance(ctx context.Context, id int64) bool
	FindResourceInstanceByID(ctx context.Context, id int64) *entity.ResourceInstance
	CountResourceInstanceByPool(ctx context.Context, poolID int64) int64
}

// ResourceRepoImpl 默认实现，组合三个底层仓储实现
type ResourceRepoImpl struct {
	domainRepo   *ResourceDomainRepoImpl
	poolRepo     *ResourcePoolRepoImpl
	instanceRepo *ResourceInstanceRepoImpl
}

// NewResourceRepo 返回默认的聚合仓储实现
func NewResourceRepo() ResourceRepo {
	return &ResourceRepoImpl{
		domainRepo:   &ResourceDomainRepoImpl{},
		poolRepo:     &ResourcePoolRepoImpl{},
		instanceRepo: &ResourceInstanceRepoImpl{},
	}
}

var _ ResourceRepo = (*ResourceRepoImpl)(nil)

// ============ 资源域实现 ============

func (r *ResourceRepoImpl) ListResourceDomain(ctx context.Context, req *ListResourceDomainReq) *ListResourceDomainResp {
	sb := pgq.Select("*").From("resource_domains").
		Where(pgq.Expr("deleted_at IS NULL"))
	countSb := pgq.Select("COUNT(*)").From("resource_domains").
		Where(pgq.Expr("deleted_at IS NULL"))

	if req != nil && req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	sb = sb.OrderBy("sort_order ASC", "id ASC")

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}

	list, ok := postgres.Select[entity.ResourceDomain](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListResourceDomainResp{List: []entity.ResourceDomain{}, Count: total}
	}
	return &ListResourceDomainResp{List: list, Count: total}
}

func (r *ResourceRepoImpl) ListPublicResourceDomain(ctx context.Context, req *ListPublicResourceDomainReq) *ListResourceDomainResp {
	// 仅返回 status=1 (active) 的资源域
	sb := pgq.Select("*").From("resource_domains").
		Where(pgq.Expr("deleted_at IS NULL")).
		Where(pgq.Expr("status = ?", 1))
	countSb := pgq.Select("COUNT(*)").From("resource_domains").
		Where(pgq.Expr("deleted_at IS NULL")).
		Where(pgq.Expr("status = ?", 1))

	if req != nil && req.Region != nil && *req.Region != "" {
		sb = sb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Region+"%"))
		countSb = countSb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Region+"%"))
	}
	sb = sb.OrderBy("sort_order ASC", "id ASC")

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}

	list, ok := postgres.Select[entity.ResourceDomain](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListResourceDomainResp{List: []entity.ResourceDomain{}, Count: total}
	}
	return &ListResourceDomainResp{List: list, Count: total}
}

func (r *ResourceRepoImpl) CreateResourceDomain(ctx context.Context, e *entity.ResourceDomain) bool {
	return r.domainRepo.Create(ctx, e)
}

func (r *ResourceRepoImpl) UpdateResourceDomain(ctx context.Context, e *entity.ResourceDomain) bool {
	return r.domainRepo.Update(ctx, e)
}

func (r *ResourceRepoImpl) DeleteResourceDomain(ctx context.Context, id int64) bool {
	return r.domainRepo.Delete(ctx, id)
}

func (r *ResourceRepoImpl) FindResourceDomainByID(ctx context.Context, id int64) *entity.ResourceDomain {
	return r.domainRepo.FindByID(ctx, id)
}

func (r *ResourceRepoImpl) FindResourceDomainByCode(ctx context.Context, code string) *entity.ResourceDomain {
	return r.domainRepo.FindByCode(ctx, code)
}

func (r *ResourceRepoImpl) CountResourceDomainByParent(ctx context.Context, parentID int64) int64 {
	sb := pgq.Select("COUNT(*)").From("resource_domains").
		Where(pgq.Expr("parent_id = ?", parentID)).
		Where(pgq.Expr("deleted_at IS NULL"))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}

// ============ 资源池实现 ============

func (r *ResourceRepoImpl) ListResourcePool(ctx context.Context, req *ListResourcePoolReq) *ListResourcePoolResp {
	sb := pgq.Select(
		"rp.*",
		"COALESCE(rd.name, '') AS domain_name",
		"(rp.capacity_total - rp.capacity_used) AS available_capacity",
	).From("resource_pools AS rp").
		LeftJoin("resource_domains AS rd ON rd.id = rp.domain_id")
	countSb := pgq.Select("COUNT(*)").From("resource_pools AS rp")

	if req != nil {
		if req.DomainId != nil {
			sb = sb.Where(pgq.Expr("rp.domain_id = ?", *req.DomainId))
			countSb = countSb.Where(pgq.Expr("rp.domain_id = ?", *req.DomainId))
		}
		if req.Status != nil {
			sb = sb.Where(pgq.Expr("rp.status = ?", *req.Status))
			countSb = countSb.Where(pgq.Expr("rp.status = ?", *req.Status))
		}
		if req.Name != nil && *req.Name != "" {
			sb = sb.Where(pgq.Expr("rp.name ILIKE ?", "%"+*req.Name+"%"))
			countSb = countSb.Where(pgq.Expr("rp.name ILIKE ?", "%"+*req.Name+"%"))
		}
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}

	// 走 ClampPage：只补下界不封上界的话，limit 是原样透传给 SQL LIMIT 的用户输入
	// （一次请求即可全表扫描），page 过大还会让 (page-1)*limit 在 int32 里溢出成负 OFFSET。
	var reqPage, reqLimit int32
	if req != nil {
		reqPage, reqLimit = req.Page, req.Limit
	}
	page, limit := postgres.ClampPage(reqPage, reqLimit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("rp.id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[ResourcePoolWithCapacity](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListResourcePoolResp{List: []ResourcePoolWithCapacity{}, Count: total}
	}
	return &ListResourcePoolResp{List: list, Count: total}
}

func (r *ResourceRepoImpl) CreateResourcePool(ctx context.Context, e *entity.ResourcePool) bool {
	return r.poolRepo.Create(ctx, e)
}

func (r *ResourceRepoImpl) UpdateResourcePool(ctx context.Context, e *entity.ResourcePool) bool {
	return r.poolRepo.Update(ctx, e)
}

func (r *ResourceRepoImpl) DeleteResourcePool(ctx context.Context, id int64) bool {
	return r.poolRepo.Delete(ctx, id)
}

func (r *ResourceRepoImpl) FindResourcePoolByID(ctx context.Context, id int64) *entity.ResourcePool {
	return r.poolRepo.FindByID(ctx, id)
}

func (r *ResourceRepoImpl) CountResourcePoolByDomain(ctx context.Context, domainID int64) int64 {
	sb := pgq.Select("COUNT(*)").From("resource_pools").
		Where(pgq.Expr("domain_id = ?", domainID))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}

// ============ 资源实例实现 ============

func (r *ResourceRepoImpl) ListResourceInstance(ctx context.Context, req *ListResourceInstanceReq) *ListResourceInstanceResp {
	sb := pgq.Select("*").From("resource_instances")
	countSb := pgq.Select("COUNT(*)").From("resource_instances")

	if req != nil {
		if req.PoolId > 0 {
			sb = sb.Where(pgq.Expr("pool_id = ?", req.PoolId))
			countSb = countSb.Where(pgq.Expr("pool_id = ?", req.PoolId))
		}
		if req.Status != nil {
			sb = sb.Where(pgq.Expr("status = ?", *req.Status))
			countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
		}
		if req.Name != nil && *req.Name != "" {
			sb = sb.Where(pgq.Expr("identifier ILIKE ?", "%"+*req.Name+"%"))
			countSb = countSb.Where(pgq.Expr("identifier ILIKE ?", "%"+*req.Name+"%"))
		}
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}

	// 走 ClampPage：只补下界不封上界的话，limit 是原样透传给 SQL LIMIT 的用户输入
	// （一次请求即可全表扫描），page 过大还会让 (page-1)*limit 在 int32 里溢出成负 OFFSET。
	var reqPage, reqLimit int32
	if req != nil {
		reqPage, reqLimit = req.Page, req.Limit
	}
	page, limit := postgres.ClampPage(reqPage, reqLimit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ResourceInstance](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListResourceInstanceResp{List: []entity.ResourceInstance{}, Count: total}
	}
	return &ListResourceInstanceResp{List: list, Count: total}
}

func (r *ResourceRepoImpl) CreateResourceInstance(ctx context.Context, e *entity.ResourceInstance) bool {
	return r.instanceRepo.Create(ctx, e)
}

func (r *ResourceRepoImpl) UpdateResourceInstance(ctx context.Context, e *entity.ResourceInstance) bool {
	return r.instanceRepo.Update(ctx, e)
}

func (r *ResourceRepoImpl) DeleteResourceInstance(ctx context.Context, id int64) bool {
	return r.instanceRepo.Delete(ctx, id)
}

func (r *ResourceRepoImpl) FindResourceInstanceByID(ctx context.Context, id int64) *entity.ResourceInstance {
	return r.instanceRepo.FindByID(ctx, id)
}

func (r *ResourceRepoImpl) CountResourceInstanceByPool(ctx context.Context, poolID int64) int64 {
	sb := pgq.Select("COUNT(*)").From("resource_instances").
		Where(pgq.Expr("pool_id = ?", poolID))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}
