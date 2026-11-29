// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/service_instance_config.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 service_instance_config_repo.go 文件（如果不存在）
//   2. 定义 ServiceInstanceConfigRepo 接口并嵌入 ServiceInstanceConfigRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 service_instance_config_repo.go 中实现该方法，接收者为 (*ServiceInstanceConfigRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ServiceInstanceConfigRepo interface {
//       ServiceInstanceConfigRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ServiceInstanceConfigWithRelations, error)  // 自定义方法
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

type ServiceInstanceConfigFindListReq struct {
	Page              int32   `db:"page" json:"page"`
	Limit             int32   `db:"limit" json:"limit"`
	ServiceInstanceId *int64  `db:"service_instance_id" json:"service_instance_id"`
	SpecTemplateId    *int64  `db:"spec_template_id" json:"spec_template_id"`
	SpecOptionId      *int64  `db:"spec_option_id" json:"spec_option_id"`
	CurrentValue      *string `db:"current_value" json:"current_value"`
	PendingValue      *string `db:"pending_value" json:"pending_value"`
	EffectiveAt       *int64  `db:"effective_at" json:"effective_at"`
}

type ServiceInstanceConfigFindListResp struct {
	List  []entity.ServiceInstanceConfig `db:"list" json:"list"`
	Count int64                          `db:"count" json:"count"`
}

// ServiceInstanceConfigRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 service_instance_config_repo.go 中的 ServiceInstanceConfigRepo 接口
type ServiceInstanceConfigRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ServiceInstanceConfig
	FindList(ctx context.Context, req *ServiceInstanceConfigFindListReq) *ServiceInstanceConfigFindListResp
	Create(ctx context.Context, serviceInstanceConfig *entity.ServiceInstanceConfig) bool
	Update(ctx context.Context, serviceInstanceConfig *entity.ServiceInstanceConfig) bool
	Delete(ctx context.Context, id int64) bool
}

// ServiceInstanceConfigRepoImpl 仓储实现
type ServiceInstanceConfigRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ServiceInstanceConfigRepoImpl) FindByID(ctx context.Context, id int64) *entity.ServiceInstanceConfig {
	sb := pgq.Select("*").From("service_instance_configs")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.ServiceInstanceConfig](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ServiceInstanceConfigRepoImpl) FindList(ctx context.Context, req *ServiceInstanceConfigFindListReq) *ServiceInstanceConfigFindListResp {
	sb := pgq.Select("*").From("service_instance_configs")
	countSb := pgq.Select("COUNT(*)").From("service_instance_configs")
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.SpecTemplateId != nil {
		sb = sb.Where(pgq.Expr("spec_template_id = ?", *req.SpecTemplateId))
		countSb = countSb.Where(pgq.Expr("spec_template_id = ?", *req.SpecTemplateId))
	}
	if req.SpecOptionId != nil {
		sb = sb.Where(pgq.Expr("spec_option_id = ?", *req.SpecOptionId))
		countSb = countSb.Where(pgq.Expr("spec_option_id = ?", *req.SpecOptionId))
	}
	if req.CurrentValue != nil && *req.CurrentValue != "" {
		sb = sb.Where(pgq.Expr("current_value ILIKE ?", "%"+*req.CurrentValue+"%"))
		countSb = countSb.Where(pgq.Expr("current_value ILIKE ?", "%"+*req.CurrentValue+"%"))
	}
	if req.PendingValue != nil && *req.PendingValue != "" {
		sb = sb.Where(pgq.Expr("pending_value ILIKE ?", "%"+*req.PendingValue+"%"))
		countSb = countSb.Where(pgq.Expr("pending_value ILIKE ?", "%"+*req.PendingValue+"%"))
	}
	if req.EffectiveAt != nil {
		sb = sb.Where(pgq.Expr("effective_at = ?", *req.EffectiveAt))
		countSb = countSb.Where(pgq.Expr("effective_at = ?", *req.EffectiveAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ServiceInstanceConfigFindListResp{List: []entity.ServiceInstanceConfig{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ServiceInstanceConfigFindListResp{List: []entity.ServiceInstanceConfig{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ServiceInstanceConfig](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ServiceInstanceConfigFindListResp{List: []entity.ServiceInstanceConfig{}, Count: total}
	}
	return &ServiceInstanceConfigFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ServiceInstanceConfigRepoImpl) Create(ctx context.Context, serviceInstanceConfig *entity.ServiceInstanceConfig) bool {
	req := serviceInstanceConfig
	ib := pgq.Insert("service_instance_configs").Columns(
		"service_instance_id", "spec_template_id", "spec_option_id", "current_value", "pending_value", "effective_at",
	).Values(
		req.ServiceInstanceId, req.SpecTemplateId, req.SpecOptionId, req.CurrentValue, req.PendingValue, req.EffectiveAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ServiceInstanceConfig])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ServiceInstanceConfigRepoImpl) Update(ctx context.Context, serviceInstanceConfig *entity.ServiceInstanceConfig) bool {
	req := serviceInstanceConfig
	ub := pgq.Update("service_instance_configs")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("spec_template_id", req.SpecTemplateId)
	ub = ub.Set("spec_option_id", req.SpecOptionId)
	ub = ub.Set("current_value", req.CurrentValue)
	ub = ub.Set("pending_value", req.PendingValue)
	ub = ub.Set("effective_at", req.EffectiveAt)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ServiceInstanceConfig](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ServiceInstanceConfigRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("service_instance_configs")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
