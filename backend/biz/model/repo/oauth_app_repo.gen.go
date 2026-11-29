// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/oauth_app.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 oauth_app_repo.go 文件（如果不存在）
//   2. 定义 OauthAppRepo 接口并嵌入 OauthAppRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 oauth_app_repo.go 中实现该方法，接收者为 (*OauthAppRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OauthAppRepo interface {
//       OauthAppRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OauthAppWithRelations, error)  // 自定义方法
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

type OauthAppFindListReq struct {
	Page             int32   `db:"page" json:"page"`
	Limit            int32   `db:"limit" json:"limit"`
	UserId           *int64  `db:"user_id" json:"user_id"`
	ClientSecretHash *string `db:"client_secret_hash" json:"client_secret_hash"`
	Name             *string `db:"name" json:"name"`
	Description      *string `db:"description" json:"description"`
	Icon             *string `db:"icon" json:"icon"`
	HomepageUrl      *string `db:"homepage_url" json:"homepage_url"`
	RedirectUri      *string `db:"redirect_uri" json:"redirect_uri"`
	Scopes           *string `db:"scopes" json:"scopes"`
	Status           *int32  `db:"status" json:"status"`
}

type OauthAppFindListResp struct {
	List  []entity.OauthApp `db:"list" json:"list"`
	Count int64             `db:"count" json:"count"`
}

// OauthAppRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 oauth_app_repo.go 中的 OauthAppRepo 接口
type OauthAppRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.OauthApp
	FindByClientId(ctx context.Context, clientId string) *entity.OauthApp
	FindList(ctx context.Context, req *OauthAppFindListReq) *OauthAppFindListResp
	Create(ctx context.Context, oauthApp *entity.OauthApp) bool
	Update(ctx context.Context, oauthApp *entity.OauthApp) bool
	Delete(ctx context.Context, id int64) bool
}

// OauthAppRepoImpl 仓储实现
type OauthAppRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OauthAppRepoImpl) FindByID(ctx context.Context, id int64) *entity.OauthApp {
	sb := pgq.Select("*").From("oauth_apps")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OauthApp](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByClientId 根据 client_id 查询单条记录
func (r *OauthAppRepoImpl) FindByClientId(ctx context.Context, clientId string) *entity.OauthApp {
	sb := pgq.Select("*").From("oauth_apps")
	sb = sb.Where(pgq.Expr("client_id = ?", clientId))
	result, ok := postgres.Get[entity.OauthApp](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OauthAppRepoImpl) FindList(ctx context.Context, req *OauthAppFindListReq) *OauthAppFindListResp {
	sb := pgq.Select("*").From("oauth_apps")
	countSb := pgq.Select("COUNT(*)").From("oauth_apps")
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.ClientSecretHash != nil && *req.ClientSecretHash != "" {
		sb = sb.Where(pgq.Expr("client_secret_hash ILIKE ?", "%"+*req.ClientSecretHash+"%"))
		countSb = countSb.Where(pgq.Expr("client_secret_hash ILIKE ?", "%"+*req.ClientSecretHash+"%"))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Icon != nil && *req.Icon != "" {
		sb = sb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
		countSb = countSb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
	}
	if req.HomepageUrl != nil && *req.HomepageUrl != "" {
		sb = sb.Where(pgq.Expr("homepage_url ILIKE ?", "%"+*req.HomepageUrl+"%"))
		countSb = countSb.Where(pgq.Expr("homepage_url ILIKE ?", "%"+*req.HomepageUrl+"%"))
	}
	if req.RedirectUri != nil && *req.RedirectUri != "" {
		sb = sb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
		countSb = countSb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
	}
	if req.Scopes != nil && *req.Scopes != "" {
		sb = sb.Where(pgq.Expr("scopes ILIKE ?", "%"+*req.Scopes+"%"))
		countSb = countSb.Where(pgq.Expr("scopes ILIKE ?", "%"+*req.Scopes+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OauthApp](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: total}
	}
	return &OauthAppFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OauthAppRepoImpl) Create(ctx context.Context, oauthApp *entity.OauthApp) bool {
	req := oauthApp
	ib := pgq.Insert("oauth_apps").Columns(
		"user_id", "client_id", "client_secret_hash", "name", "description", "icon", "homepage_url", "redirect_uri", "scopes", "status",
	).Values(
		req.UserId, req.ClientId, req.ClientSecretHash, req.Name, req.Description, req.Icon, req.HomepageUrl, req.RedirectUri, req.Scopes, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OauthApp])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OauthAppRepoImpl) Update(ctx context.Context, oauthApp *entity.OauthApp) bool {
	req := oauthApp
	ub := pgq.Update("oauth_apps")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("client_id", req.ClientId)
	ub = ub.Set("client_secret_hash", req.ClientSecretHash)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("icon", req.Icon)
	ub = ub.Set("homepage_url", req.HomepageUrl)
	ub = ub.Set("redirect_uri", req.RedirectUri)
	ub = ub.Set("scopes", req.Scopes)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OauthApp](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OauthAppRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("oauth_apps")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
