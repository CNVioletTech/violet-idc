// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/oauth_authorization_code.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 oauth_authorization_code_repo.go 文件（如果不存在）
//   2. 定义 OauthAuthorizationCodeRepo 接口并嵌入 OauthAuthorizationCodeRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 oauth_authorization_code_repo.go 中实现该方法，接收者为 (*OauthAuthorizationCodeRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OauthAuthorizationCodeRepo interface {
//       OauthAuthorizationCodeRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OauthAuthorizationCodeWithRelations, error)  // 自定义方法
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

type OauthAuthorizationCodeFindListReq struct {
	Page                int32   `db:"page" json:"page"`
	Limit               int32   `db:"limit" json:"limit"`
	ClientId            *string `db:"client_id" json:"client_id"`
	UserId              *int64  `db:"user_id" json:"user_id"`
	RedirectUri         *string `db:"redirect_uri" json:"redirect_uri"`
	Scope               *string `db:"scope" json:"scope"`
	CodeChallenge       *string `db:"code_challenge" json:"code_challenge"`
	CodeChallengeMethod *string `db:"code_challenge_method" json:"code_challenge_method"`
	ExpiresAt           *int64  `db:"expires_at" json:"expires_at"`
	Used                *bool   `db:"used" json:"used"`
}

type OauthAuthorizationCodeFindListResp struct {
	List  []entity.OauthAuthorizationCode `db:"list" json:"list"`
	Count int64                           `db:"count" json:"count"`
}

// OauthAuthorizationCodeRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 oauth_authorization_code_repo.go 中的 OauthAuthorizationCodeRepo 接口
type OauthAuthorizationCodeRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.OauthAuthorizationCode
	FindByCode(ctx context.Context, code string) *entity.OauthAuthorizationCode
	FindList(ctx context.Context, req *OauthAuthorizationCodeFindListReq) *OauthAuthorizationCodeFindListResp
	Create(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool
	Update(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool
	Delete(ctx context.Context, id int64) bool
}

// OauthAuthorizationCodeRepoImpl 仓储实现
type OauthAuthorizationCodeRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OauthAuthorizationCodeRepoImpl) FindByID(ctx context.Context, id int64) *entity.OauthAuthorizationCode {
	sb := pgq.Select("*").From("oauth_authorization_codes")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OauthAuthorizationCode](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByCode 根据 code 查询单条记录
func (r *OauthAuthorizationCodeRepoImpl) FindByCode(ctx context.Context, code string) *entity.OauthAuthorizationCode {
	sb := pgq.Select("*").From("oauth_authorization_codes")
	sb = sb.Where(pgq.Expr("code = ?", code))
	result, ok := postgres.Get[entity.OauthAuthorizationCode](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OauthAuthorizationCodeRepoImpl) FindList(ctx context.Context, req *OauthAuthorizationCodeFindListReq) *OauthAuthorizationCodeFindListResp {
	sb := pgq.Select("*").From("oauth_authorization_codes")
	countSb := pgq.Select("COUNT(*)").From("oauth_authorization_codes")
	if req.ClientId != nil && *req.ClientId != "" {
		sb = sb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
		countSb = countSb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.RedirectUri != nil && *req.RedirectUri != "" {
		sb = sb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
		countSb = countSb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
	}
	if req.Scope != nil && *req.Scope != "" {
		sb = sb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
		countSb = countSb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
	}
	if req.CodeChallenge != nil && *req.CodeChallenge != "" {
		sb = sb.Where(pgq.Expr("code_challenge ILIKE ?", "%"+*req.CodeChallenge+"%"))
		countSb = countSb.Where(pgq.Expr("code_challenge ILIKE ?", "%"+*req.CodeChallenge+"%"))
	}
	if req.CodeChallengeMethod != nil && *req.CodeChallengeMethod != "" {
		sb = sb.Where(pgq.Expr("code_challenge_method ILIKE ?", "%"+*req.CodeChallengeMethod+"%"))
		countSb = countSb.Where(pgq.Expr("code_challenge_method ILIKE ?", "%"+*req.CodeChallengeMethod+"%"))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}
	if req.Used != nil {
		sb = sb.Where(pgq.Expr("used = ?", *req.Used))
		countSb = countSb.Where(pgq.Expr("used = ?", *req.Used))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OauthAuthorizationCode](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: total}
	}
	return &OauthAuthorizationCodeFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OauthAuthorizationCodeRepoImpl) Create(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool {
	req := oauthAuthorizationCode
	ib := pgq.Insert("oauth_authorization_codes").Columns(
		"code", "client_id", "user_id", "redirect_uri", "scope", "code_challenge", "code_challenge_method", "expires_at", "used",
	).Values(
		req.Code, req.ClientId, req.UserId, req.RedirectUri, req.Scope, req.CodeChallenge, req.CodeChallengeMethod, req.ExpiresAt, req.Used,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OauthAuthorizationCode])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OauthAuthorizationCodeRepoImpl) Update(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool {
	req := oauthAuthorizationCode
	ub := pgq.Update("oauth_authorization_codes")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("code", req.Code)
	ub = ub.Set("client_id", req.ClientId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("redirect_uri", req.RedirectUri)
	ub = ub.Set("scope", req.Scope)
	ub = ub.Set("code_challenge", req.CodeChallenge)
	ub = ub.Set("code_challenge_method", req.CodeChallengeMethod)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("used", req.Used)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OauthAuthorizationCode](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OauthAuthorizationCodeRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("oauth_authorization_codes")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
