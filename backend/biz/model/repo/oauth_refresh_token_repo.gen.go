// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/oauth_refresh_token.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 oauth_refresh_token_repo.go 文件（如果不存在）
//   2. 定义 OauthRefreshTokenRepo 接口并嵌入 OauthRefreshTokenRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 oauth_refresh_token_repo.go 中实现该方法，接收者为 (*OauthRefreshTokenRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OauthRefreshTokenRepo interface {
//       OauthRefreshTokenRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OauthRefreshTokenWithRelations, error)  // 自定义方法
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

type OauthRefreshTokenFindListReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	ClientId  *string `db:"client_id" json:"client_id"`
	UserId    *int64  `db:"user_id" json:"user_id"`
	Scope     *string `db:"scope" json:"scope"`
	ExpiresAt *int64  `db:"expires_at" json:"expires_at"`
	Revoked   *bool   `db:"revoked" json:"revoked"`
}

type OauthRefreshTokenFindListResp struct {
	List  []entity.OauthRefreshToken `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// OauthRefreshTokenRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 oauth_refresh_token_repo.go 中的 OauthRefreshTokenRepo 接口
type OauthRefreshTokenRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.OauthRefreshToken
	FindByTokenHash(ctx context.Context, tokenHash string) *entity.OauthRefreshToken
	FindList(ctx context.Context, req *OauthRefreshTokenFindListReq) *OauthRefreshTokenFindListResp
	Create(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool
	Update(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool
	Delete(ctx context.Context, id int64) bool
}

// OauthRefreshTokenRepoImpl 仓储实现
type OauthRefreshTokenRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OauthRefreshTokenRepoImpl) FindByID(ctx context.Context, id int64) *entity.OauthRefreshToken {
	sb := pgq.Select("*").From("oauth_refresh_tokens")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OauthRefreshToken](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByTokenHash 根据 token_hash 查询单条记录
func (r *OauthRefreshTokenRepoImpl) FindByTokenHash(ctx context.Context, tokenHash string) *entity.OauthRefreshToken {
	sb := pgq.Select("*").From("oauth_refresh_tokens")
	sb = sb.Where(pgq.Expr("token_hash = ?", tokenHash))
	result, ok := postgres.Get[entity.OauthRefreshToken](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OauthRefreshTokenRepoImpl) FindList(ctx context.Context, req *OauthRefreshTokenFindListReq) *OauthRefreshTokenFindListResp {
	sb := pgq.Select("*").From("oauth_refresh_tokens")
	countSb := pgq.Select("COUNT(*)").From("oauth_refresh_tokens")
	if req.ClientId != nil && *req.ClientId != "" {
		sb = sb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
		countSb = countSb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.Scope != nil && *req.Scope != "" {
		sb = sb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
		countSb = countSb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}
	if req.Revoked != nil {
		sb = sb.Where(pgq.Expr("revoked = ?", *req.Revoked))
		countSb = countSb.Where(pgq.Expr("revoked = ?", *req.Revoked))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OauthRefreshToken](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: total}
	}
	return &OauthRefreshTokenFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OauthRefreshTokenRepoImpl) Create(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool {
	req := oauthRefreshToken
	ib := pgq.Insert("oauth_refresh_tokens").Columns(
		"token_hash", "client_id", "user_id", "scope", "expires_at", "revoked",
	).Values(
		req.TokenHash, req.ClientId, req.UserId, req.Scope, req.ExpiresAt, req.Revoked,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OauthRefreshToken])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OauthRefreshTokenRepoImpl) Update(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool {
	req := oauthRefreshToken
	ub := pgq.Update("oauth_refresh_tokens")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("token_hash", req.TokenHash)
	ub = ub.Set("client_id", req.ClientId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("scope", req.Scope)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("revoked", req.Revoked)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OauthRefreshToken](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OauthRefreshTokenRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("oauth_refresh_tokens")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
