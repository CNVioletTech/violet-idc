// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/user.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 user_repo.go 文件（如果不存在）
//   2. 定义 UserRepo 接口并嵌入 UserRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 user_repo.go 中实现该方法，接收者为 (*UserRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 user_repo.go 中实现）:
//   - FindByIDs
//
// 示例:
//   type UserRepo interface {
//       UserRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*UserWithRelations, error)  // 自定义方法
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

type UserFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	Status         *int32  `db:"status" json:"status"`
	Permission     *int32  `db:"permission" json:"permission"`
	Nickname       *string `db:"nickname" json:"nickname"`
	RealName       *string `db:"real_name" json:"real_name"`
	Avatar         *string `db:"avatar" json:"avatar"`
	Sex            *int32  `db:"sex" json:"sex"`
	Birthday       *string `db:"birthday" json:"birthday"`
	LastLoginIp    *string `db:"last_login_ip" json:"last_login_ip"`
	LastLoginAt    *int64  `db:"last_login_at" json:"last_login_at"`
	LoginFailCount *int32  `db:"login_fail_count" json:"login_fail_count"`
	LockedUntil    *int64  `db:"locked_until" json:"locked_until"`
	WechatOpenid   *string `db:"wechat_openid" json:"wechat_openid"`
	WechatUnionid  *string `db:"wechat_unionid" json:"wechat_unionid"`
	YigeId         *string `db:"yige_id" json:"yige_id"`
	Score          *int32  `db:"score" json:"score"`
	Level          *int32  `db:"level" json:"level"`
	OrganizationId *int64  `db:"organization_id" json:"organization_id"`
	Introduction   *string `db:"introduction" json:"introduction"`
	Remark         *string `db:"remark" json:"remark"`
}

type UserFindListResp struct {
	List  []entity.User `db:"list" json:"list"`
	Count int64         `db:"count" json:"count"`
}

// UserRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 user_repo.go 中的 UserRepo 接口
type UserRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.User
	FindByUsername(ctx context.Context, username string) *entity.User
	FindByPhone(ctx context.Context, phone string) *entity.User
	FindByEmail(ctx context.Context, email string) *entity.User
	FindList(ctx context.Context, req *UserFindListReq) *UserFindListResp
	Create(ctx context.Context, user *entity.User) bool
	Update(ctx context.Context, user *entity.User) bool
	Delete(ctx context.Context, id int64) bool
}

// UserRepoImpl 仓储实现
type UserRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *UserRepoImpl) FindByID(ctx context.Context, id int64) *entity.User {
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByUsername 根据 username 查询单条记录
func (r *UserRepoImpl) FindByUsername(ctx context.Context, username string) *entity.User {
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("username = ?", username))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByPhone 根据 phone 查询单条记录
func (r *UserRepoImpl) FindByPhone(ctx context.Context, phone string) *entity.User {
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("phone = ?", phone))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByEmail 根据 email 查询单条记录
func (r *UserRepoImpl) FindByEmail(ctx context.Context, email string) *entity.User {
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("email = ?", email))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *UserRepoImpl) FindList(ctx context.Context, req *UserFindListReq) *UserFindListResp {
	sb := pgq.Select("*").From("users")
	countSb := pgq.Select("COUNT(*)").From("users")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.Permission != nil {
		sb = sb.Where(pgq.Expr("permission = ?", *req.Permission))
		countSb = countSb.Where(pgq.Expr("permission = ?", *req.Permission))
	}
	if req.Nickname != nil && *req.Nickname != "" {
		sb = sb.Where(pgq.Expr("nickname ILIKE ?", "%"+*req.Nickname+"%"))
		countSb = countSb.Where(pgq.Expr("nickname ILIKE ?", "%"+*req.Nickname+"%"))
	}
	if req.RealName != nil && *req.RealName != "" {
		sb = sb.Where(pgq.Expr("real_name ILIKE ?", "%"+*req.RealName+"%"))
		countSb = countSb.Where(pgq.Expr("real_name ILIKE ?", "%"+*req.RealName+"%"))
	}
	if req.Avatar != nil && *req.Avatar != "" {
		sb = sb.Where(pgq.Expr("avatar ILIKE ?", "%"+*req.Avatar+"%"))
		countSb = countSb.Where(pgq.Expr("avatar ILIKE ?", "%"+*req.Avatar+"%"))
	}
	if req.Sex != nil {
		sb = sb.Where(pgq.Expr("sex = ?", *req.Sex))
		countSb = countSb.Where(pgq.Expr("sex = ?", *req.Sex))
	}
	if req.Birthday != nil && *req.Birthday != "" {
		sb = sb.Where(pgq.Expr("birthday::text ILIKE ?", "%"+*req.Birthday+"%"))
		countSb = countSb.Where(pgq.Expr("birthday::text ILIKE ?", "%"+*req.Birthday+"%"))
	}
	if req.LastLoginIp != nil && *req.LastLoginIp != "" {
		sb = sb.Where(pgq.Expr("last_login_ip ILIKE ?", "%"+*req.LastLoginIp+"%"))
		countSb = countSb.Where(pgq.Expr("last_login_ip ILIKE ?", "%"+*req.LastLoginIp+"%"))
	}
	if req.LastLoginAt != nil {
		sb = sb.Where(pgq.Expr("last_login_at = ?", *req.LastLoginAt))
		countSb = countSb.Where(pgq.Expr("last_login_at = ?", *req.LastLoginAt))
	}
	if req.LoginFailCount != nil {
		sb = sb.Where(pgq.Expr("login_fail_count = ?", *req.LoginFailCount))
		countSb = countSb.Where(pgq.Expr("login_fail_count = ?", *req.LoginFailCount))
	}
	if req.LockedUntil != nil {
		sb = sb.Where(pgq.Expr("locked_until = ?", *req.LockedUntil))
		countSb = countSb.Where(pgq.Expr("locked_until = ?", *req.LockedUntil))
	}
	if req.WechatOpenid != nil {
		sb = sb.Where(pgq.Expr("wechat_openid = ?", *req.WechatOpenid))
		countSb = countSb.Where(pgq.Expr("wechat_openid = ?", *req.WechatOpenid))
	}
	if req.WechatUnionid != nil {
		sb = sb.Where(pgq.Expr("wechat_unionid = ?", *req.WechatUnionid))
		countSb = countSb.Where(pgq.Expr("wechat_unionid = ?", *req.WechatUnionid))
	}
	if req.YigeId != nil && *req.YigeId != "" {
		sb = sb.Where(pgq.Expr("yige_id ILIKE ?", "%"+*req.YigeId+"%"))
		countSb = countSb.Where(pgq.Expr("yige_id ILIKE ?", "%"+*req.YigeId+"%"))
	}
	if req.Score != nil {
		sb = sb.Where(pgq.Expr("score = ?", *req.Score))
		countSb = countSb.Where(pgq.Expr("score = ?", *req.Score))
	}
	if req.Level != nil {
		sb = sb.Where(pgq.Expr("level = ?", *req.Level))
		countSb = countSb.Where(pgq.Expr("level = ?", *req.Level))
	}
	if req.OrganizationId != nil {
		sb = sb.Where(pgq.Expr("organization_id = ?", *req.OrganizationId))
		countSb = countSb.Where(pgq.Expr("organization_id = ?", *req.OrganizationId))
	}
	if req.Introduction != nil && *req.Introduction != "" {
		sb = sb.Where(pgq.Expr("introduction ILIKE ?", "%"+*req.Introduction+"%"))
		countSb = countSb.Where(pgq.Expr("introduction ILIKE ?", "%"+*req.Introduction+"%"))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &UserFindListResp{List: []entity.User{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &UserFindListResp{List: []entity.User{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.User](ctx, globals.DB.Pool, sb)
	if !ok {
		return &UserFindListResp{List: []entity.User{}, Count: total}
	}
	return &UserFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *UserRepoImpl) Create(ctx context.Context, user *entity.User) bool {
	req := user
	ib := pgq.Insert("users").Columns(
		"username", "password", "status", "permission", "nickname", "real_name", "avatar", "sex", "birthday", "phone", "email", "last_login_ip", "last_login_at", "login_fail_count", "locked_until", "wechat_openid", "wechat_unionid", "yige_id", "score", "level", "organization_id", "introduction", "org_info", "setting", "roles", "remark", "extra",
	).Values(
		req.Username, req.Password, req.Status, req.Permission, req.Nickname, req.RealName, req.Avatar, req.Sex, req.Birthday, req.Phone, req.Email, req.LastLoginIp, req.LastLoginAt, req.LoginFailCount, req.LockedUntil, req.WechatOpenid, req.WechatUnionid, req.YigeId, req.Score, req.Level, req.OrganizationId, req.Introduction, req.OrgInfo, req.Setting, req.Roles, req.Remark, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.User])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *UserRepoImpl) Update(ctx context.Context, user *entity.User) bool {
	req := user
	ub := pgq.Update("users")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("username", req.Username)
	ub = ub.Set("password", req.Password)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("permission", req.Permission)
	ub = ub.Set("nickname", req.Nickname)
	ub = ub.Set("real_name", req.RealName)
	ub = ub.Set("avatar", req.Avatar)
	ub = ub.Set("sex", req.Sex)
	ub = ub.Set("birthday", req.Birthday)
	ub = ub.Set("phone", req.Phone)
	ub = ub.Set("email", req.Email)
	ub = ub.Set("last_login_ip", req.LastLoginIp)
	ub = ub.Set("last_login_at", req.LastLoginAt)
	ub = ub.Set("login_fail_count", req.LoginFailCount)
	ub = ub.Set("locked_until", req.LockedUntil)
	ub = ub.Set("wechat_openid", req.WechatOpenid)
	ub = ub.Set("wechat_unionid", req.WechatUnionid)
	ub = ub.Set("yige_id", req.YigeId)
	ub = ub.Set("score", req.Score)
	ub = ub.Set("level", req.Level)
	ub = ub.Set("organization_id", req.OrganizationId)
	ub = ub.Set("introduction", req.Introduction)
	ub = ub.Set("org_info", req.OrgInfo)
	ub = ub.Set("setting", req.Setting)
	ub = ub.Set("roles", req.Roles)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.User](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *UserRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("users")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
