// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/user_oauth.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 user_oauth_repo.go 文件（如果不存在）
//   2. 定义 UserOauthRepo 接口并嵌入 UserOauthRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 user_oauth_repo.go 中实现该方法，接收者为 (*UserOauthRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 user_oauth_repo.go 中实现）:
//   - FindByProviderAndUID
//
// 示例:
//   type UserOauthRepo interface {
//       UserOauthRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*UserOauthWithRelations, error)  // 自定义方法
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

type UserOauthFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	UserId      *int64  `db:"user_id" json:"user_id"`
	Provider    *string `db:"provider" json:"provider"`
	ProviderUid *string `db:"provider_uid" json:"provider_uid"`
}

type UserOauthFindListResp struct {
	List  []entity.UserOauth `db:"list" json:"list"`
	Count int64              `db:"count" json:"count"`
}

// UserOauthRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 user_oauth_repo.go 中的 UserOauthRepo 接口
type UserOauthRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.UserOauth
	FindList(ctx context.Context, req *UserOauthFindListReq) *UserOauthFindListResp
	Create(ctx context.Context, userOauth *entity.UserOauth) bool
	Update(ctx context.Context, userOauth *entity.UserOauth) bool
	Delete(ctx context.Context, id int64) bool
}

// UserOauthRepoImpl 仓储实现
type UserOauthRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *UserOauthRepoImpl) FindByID(ctx context.Context, id int64) *entity.UserOauth {
	sb := pgq.Select("*").From("user_oauth")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.UserOauth](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *UserOauthRepoImpl) FindList(ctx context.Context, req *UserOauthFindListReq) *UserOauthFindListResp {
	sb := pgq.Select("*").From("user_oauth")
	countSb := pgq.Select("COUNT(*)").From("user_oauth")
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.Provider != nil && *req.Provider != "" {
		sb = sb.Where(pgq.Expr("provider ILIKE ?", "%"+*req.Provider+"%"))
		countSb = countSb.Where(pgq.Expr("provider ILIKE ?", "%"+*req.Provider+"%"))
	}
	if req.ProviderUid != nil && *req.ProviderUid != "" {
		sb = sb.Where(pgq.Expr("provider_uid ILIKE ?", "%"+*req.ProviderUid+"%"))
		countSb = countSb.Where(pgq.Expr("provider_uid ILIKE ?", "%"+*req.ProviderUid+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &UserOauthFindListResp{List: []entity.UserOauth{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &UserOauthFindListResp{List: []entity.UserOauth{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.UserOauth](ctx, globals.DB.Pool, sb)
	if !ok {
		return &UserOauthFindListResp{List: []entity.UserOauth{}, Count: total}
	}
	return &UserOauthFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *UserOauthRepoImpl) Create(ctx context.Context, userOauth *entity.UserOauth) bool {
	req := userOauth
	ib := pgq.Insert("user_oauth").Columns(
		"user_id", "provider", "provider_uid",
	).Values(
		req.UserId, req.Provider, req.ProviderUid,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.UserOauth])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *UserOauthRepoImpl) Update(ctx context.Context, userOauth *entity.UserOauth) bool {
	req := userOauth
	ub := pgq.Update("user_oauth")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("provider", req.Provider)
	ub = ub.Set("provider_uid", req.ProviderUid)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.UserOauth](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *UserOauthRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("user_oauth")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
