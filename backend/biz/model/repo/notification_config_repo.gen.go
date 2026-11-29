// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/notification_config.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 notification_config_repo.go 文件（如果不存在）
//   2. 定义 NotificationConfigRepo 接口并嵌入 NotificationConfigRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 notification_config_repo.go 中实现该方法，接收者为 (*NotificationConfigRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type NotificationConfigRepo interface {
//       NotificationConfigRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*NotificationConfigWithRelations, error)  // 自定义方法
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

type NotificationConfigFindListReq struct {
	Page    int32 `db:"page" json:"page"`
	Limit   int32 `db:"limit" json:"limit"`
	Enabled *bool `db:"enabled" json:"enabled"`
}

type NotificationConfigFindListResp struct {
	List  []entity.NotificationConfig `db:"list" json:"list"`
	Count int64                       `db:"count" json:"count"`
}

// NotificationConfigRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 notification_config_repo.go 中的 NotificationConfigRepo 接口
type NotificationConfigRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.NotificationConfig
	FindByConfigname(ctx context.Context, configname string) *entity.NotificationConfig
	FindList(ctx context.Context, req *NotificationConfigFindListReq) *NotificationConfigFindListResp
	Create(ctx context.Context, notificationConfig *entity.NotificationConfig) bool
	Update(ctx context.Context, notificationConfig *entity.NotificationConfig) bool
	Delete(ctx context.Context, id int64) bool
}

// NotificationConfigRepoImpl 仓储实现
type NotificationConfigRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *NotificationConfigRepoImpl) FindByID(ctx context.Context, id int64) *entity.NotificationConfig {
	sb := pgq.Select("*").From("notification_config")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationConfig](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByConfigname 根据 configname 查询单条记录
func (r *NotificationConfigRepoImpl) FindByConfigname(ctx context.Context, configname string) *entity.NotificationConfig {
	sb := pgq.Select("*").From("notification_config")
	sb = sb.Where(pgq.Expr("configname = ?", configname))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationConfig](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *NotificationConfigRepoImpl) FindList(ctx context.Context, req *NotificationConfigFindListReq) *NotificationConfigFindListResp {
	sb := pgq.Select("*").From("notification_config")
	countSb := pgq.Select("COUNT(*)").From("notification_config")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Enabled != nil {
		sb = sb.Where(pgq.Expr("enabled = ?", *req.Enabled))
		countSb = countSb.Where(pgq.Expr("enabled = ?", *req.Enabled))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.NotificationConfig](ctx, globals.DB.Pool, sb)
	if !ok {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: total}
	}
	return &NotificationConfigFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *NotificationConfigRepoImpl) Create(ctx context.Context, notificationConfig *entity.NotificationConfig) bool {
	req := notificationConfig
	ib := pgq.Insert("notification_config").Columns(
		"configname", "enabled", "matedata",
	).Values(
		req.Configname, req.Enabled, req.Metadata,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.NotificationConfig])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *NotificationConfigRepoImpl) Update(ctx context.Context, notificationConfig *entity.NotificationConfig) bool {
	req := notificationConfig
	ub := pgq.Update("notification_config")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("configname", req.Configname)
	ub = ub.Set("enabled", req.Enabled)
	ub = ub.Set("matedata", req.Metadata)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.NotificationConfig](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *NotificationConfigRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("notification_config")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
