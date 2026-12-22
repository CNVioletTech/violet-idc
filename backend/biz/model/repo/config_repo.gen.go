// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/config.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 config_repo.go 文件（如果不存在）
//   2. 定义 ConfigRepo 接口并嵌入 ConfigRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 config_repo.go 中实现该方法，接收者为 (*ConfigRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ConfigRepo interface {
//       ConfigRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ConfigWithRelations, error)  // 自定义方法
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

type ConfigFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	Value       *string `db:"value" json:"value"`
	Description *string `db:"description" json:"description"`
	Title       *string `db:"title" json:"title"`
	UserVisible *bool   `db:"user_visible" json:"user_visible"`
	ConfigGroup *string `db:"config_group" json:"config_group"`
	Type        *string `db:"type" json:"type"`
	ValueScope  *string `db:"value_scope" json:"value_scope"`
	NameScope   *string `db:"name_scope" json:"name_scope"`
	SortOrder   *int32  `db:"sort_order" json:"sort_order"`
}

type ConfigFindListResp struct {
	List  []entity.Config `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// ConfigRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 config_repo.go 中的 ConfigRepo 接口
type ConfigRepoBase interface {
	FindByID(ctx context.Context, id string) *entity.Config
	FindList(ctx context.Context, req *ConfigFindListReq) *ConfigFindListResp
	Create(ctx context.Context, config *entity.Config) bool
	Update(ctx context.Context, config *entity.Config) bool
	Delete(ctx context.Context, id string) bool
}

// ConfigRepoImpl 仓储实现
type ConfigRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ConfigRepoImpl) FindByID(ctx context.Context, id string) *entity.Config {
	sb := pgq.Select("*").From("config")
	sb = sb.Where(pgq.Expr("key = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Config](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ConfigRepoImpl) FindList(ctx context.Context, req *ConfigFindListReq) *ConfigFindListResp {
	sb := pgq.Select("*").From("config")
	countSb := pgq.Select("COUNT(*)").From("config")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Value != nil && *req.Value != "" {
		sb = sb.Where(pgq.Expr("value ILIKE ?", "%"+*req.Value+"%"))
		countSb = countSb.Where(pgq.Expr("value ILIKE ?", "%"+*req.Value+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.UserVisible != nil {
		sb = sb.Where(pgq.Expr("user_visible = ?", *req.UserVisible))
		countSb = countSb.Where(pgq.Expr("user_visible = ?", *req.UserVisible))
	}
	if req.ConfigGroup != nil && *req.ConfigGroup != "" {
		sb = sb.Where(pgq.Expr("config_group ILIKE ?", "%"+*req.ConfigGroup+"%"))
		countSb = countSb.Where(pgq.Expr("config_group ILIKE ?", "%"+*req.ConfigGroup+"%"))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.ValueScope != nil && *req.ValueScope != "" {
		sb = sb.Where(pgq.Expr("value_scope ILIKE ?", "%"+*req.ValueScope+"%"))
		countSb = countSb.Where(pgq.Expr("value_scope ILIKE ?", "%"+*req.ValueScope+"%"))
	}
	if req.NameScope != nil && *req.NameScope != "" {
		sb = sb.Where(pgq.Expr("name_scope ILIKE ?", "%"+*req.NameScope+"%"))
		countSb = countSb.Where(pgq.Expr("name_scope ILIKE ?", "%"+*req.NameScope+"%"))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ConfigFindListResp{List: []entity.Config{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ConfigFindListResp{List: []entity.Config{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("key DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Config](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ConfigFindListResp{List: []entity.Config{}, Count: total}
	}
	return &ConfigFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ConfigRepoImpl) Create(ctx context.Context, config *entity.Config) bool {
	req := config
	ib := pgq.Insert("config").Columns(
		"key", "value", "description", "title", "user_visible", "config_group", "type", "value_scope", "name_scope", "sort_order",
	).Values(
		req.Key, req.Value, req.Description, req.Title, req.UserVisible, req.ConfigGroup, req.Type, req.ValueScope, req.NameScope, req.SortOrder,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Config])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ConfigRepoImpl) Update(ctx context.Context, config *entity.Config) bool {
	req := config
	ub := pgq.Update("config")
	ub = ub.Where(pgq.Expr("key = ?", req.Key))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("value", req.Value)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("user_visible", req.UserVisible)
	ub = ub.Set("config_group", req.ConfigGroup)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("value_scope", req.ValueScope)
	ub = ub.Set("name_scope", req.NameScope)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Config](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ConfigRepoImpl) Delete(ctx context.Context, id string) bool {
	ub := pgq.Update("config")
	ub = ub.Where(pgq.Expr("key = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
