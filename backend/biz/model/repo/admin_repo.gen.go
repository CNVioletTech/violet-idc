// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/admin.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 admin_repo.go 文件（如果不存在）
//   2. 定义 AdminRepo 接口并嵌入 AdminRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 admin_repo.go 中实现该方法，接收者为 (*AdminRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type AdminRepo interface {
//       AdminRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*AdminWithRelations, error)  // 自定义方法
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

type AdminFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	Nickname       *string `db:"nickname" json:"nickname"`
	Avatar         *string `db:"avatar" json:"avatar"`
	Sex            *string `db:"sex" json:"sex"`
	Phone          *string `db:"phone" json:"phone"`
	EmailVerified  *int32  `db:"email_verified" json:"email_verified"`
	RealName       *string `db:"real_name" json:"real_name"`
	IdCard         *string `db:"id_card" json:"id_card"`
	Birthday       *string `db:"birthday" json:"birthday"`
	Introduction   *string `db:"introduction" json:"introduction"`
	OrganizationId *int64  `db:"organization_id" json:"organization_id"`
	Status         *int32  `db:"status" json:"status"`
	Deleted        *bool   `db:"deleted" json:"deleted"`
	TenantId       *int64  `db:"tenant_id" json:"tenant_id"`
	TotpSecret     *string `db:"totp_secret" json:"totp_secret"`
	TotpEnabled    *bool   `db:"totp_enabled" json:"totp_enabled"`
	LastLoginIp    *string `db:"last_login_ip" json:"last_login_ip"`
	LastLoginAt    *int64  `db:"last_login_at" json:"last_login_at"`
	LoginFailCount *int32  `db:"login_fail_count" json:"login_fail_count"`
	LockedUntil    *int64  `db:"locked_until" json:"locked_until"`
	RoleId         *int64  `db:"role_id" json:"role_id"`
	Remark         *string `db:"remark" json:"remark"`
}

type AdminFindListResp struct {
	List  []entity.Admin `db:"list" json:"list"`
	Count int64          `db:"count" json:"count"`
}

// AdminRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 admin_repo.go 中的 AdminRepo 接口
type AdminRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Admin
	FindByUsername(ctx context.Context, username string) *entity.Admin
	FindByEmail(ctx context.Context, email string) *entity.Admin
	FindList(ctx context.Context, req *AdminFindListReq) *AdminFindListResp
	Create(ctx context.Context, admin *entity.Admin) bool
	Update(ctx context.Context, admin *entity.Admin) bool
	Delete(ctx context.Context, id int64) bool
}

// AdminRepoImpl 仓储实现
type AdminRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *AdminRepoImpl) FindByID(ctx context.Context, id int64) *entity.Admin {
	sb := pgq.Select("*").From("admins")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Admin](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByUsername 根据 username 查询单条记录
func (r *AdminRepoImpl) FindByUsername(ctx context.Context, username string) *entity.Admin {
	sb := pgq.Select("*").From("admins")
	sb = sb.Where(pgq.Expr("username = ?", username))
	result, ok := postgres.Get[entity.Admin](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByEmail 根据 email 查询单条记录
func (r *AdminRepoImpl) FindByEmail(ctx context.Context, email string) *entity.Admin {
	sb := pgq.Select("*").From("admins")
	sb = sb.Where(pgq.Expr("email = ?", email))
	result, ok := postgres.Get[entity.Admin](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *AdminRepoImpl) FindList(ctx context.Context, req *AdminFindListReq) *AdminFindListResp {
	sb := pgq.Select("*").From("admins")
	countSb := pgq.Select("COUNT(*)").From("admins")
	if req.Nickname != nil && *req.Nickname != "" {
		sb = sb.Where(pgq.Expr("nickname ILIKE ?", "%"+*req.Nickname+"%"))
		countSb = countSb.Where(pgq.Expr("nickname ILIKE ?", "%"+*req.Nickname+"%"))
	}
	if req.Avatar != nil && *req.Avatar != "" {
		sb = sb.Where(pgq.Expr("avatar ILIKE ?", "%"+*req.Avatar+"%"))
		countSb = countSb.Where(pgq.Expr("avatar ILIKE ?", "%"+*req.Avatar+"%"))
	}
	if req.Sex != nil && *req.Sex != "" {
		sb = sb.Where(pgq.Expr("sex ILIKE ?", "%"+*req.Sex+"%"))
		countSb = countSb.Where(pgq.Expr("sex ILIKE ?", "%"+*req.Sex+"%"))
	}
	if req.Phone != nil && *req.Phone != "" {
		sb = sb.Where(pgq.Expr("phone ILIKE ?", "%"+*req.Phone+"%"))
		countSb = countSb.Where(pgq.Expr("phone ILIKE ?", "%"+*req.Phone+"%"))
	}
	if req.EmailVerified != nil {
		sb = sb.Where(pgq.Expr("email_verified = ?", *req.EmailVerified))
		countSb = countSb.Where(pgq.Expr("email_verified = ?", *req.EmailVerified))
	}
	if req.RealName != nil && *req.RealName != "" {
		sb = sb.Where(pgq.Expr("real_name ILIKE ?", "%"+*req.RealName+"%"))
		countSb = countSb.Where(pgq.Expr("real_name ILIKE ?", "%"+*req.RealName+"%"))
	}
	if req.IdCard != nil && *req.IdCard != "" {
		sb = sb.Where(pgq.Expr("id_card ILIKE ?", "%"+*req.IdCard+"%"))
		countSb = countSb.Where(pgq.Expr("id_card ILIKE ?", "%"+*req.IdCard+"%"))
	}
	if req.Birthday != nil && *req.Birthday != "" {
		sb = sb.Where(pgq.Expr("birthday ILIKE ?", "%"+*req.Birthday+"%"))
		countSb = countSb.Where(pgq.Expr("birthday ILIKE ?", "%"+*req.Birthday+"%"))
	}
	if req.Introduction != nil && *req.Introduction != "" {
		sb = sb.Where(pgq.Expr("introduction ILIKE ?", "%"+*req.Introduction+"%"))
		countSb = countSb.Where(pgq.Expr("introduction ILIKE ?", "%"+*req.Introduction+"%"))
	}
	if req.OrganizationId != nil {
		sb = sb.Where(pgq.Expr("organization_id = ?", *req.OrganizationId))
		countSb = countSb.Where(pgq.Expr("organization_id = ?", *req.OrganizationId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.Deleted != nil {
		sb = sb.Where(pgq.Expr("deleted = ?", *req.Deleted))
		countSb = countSb.Where(pgq.Expr("deleted = ?", *req.Deleted))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.TotpSecret != nil && *req.TotpSecret != "" {
		sb = sb.Where(pgq.Expr("totp_secret ILIKE ?", "%"+*req.TotpSecret+"%"))
		countSb = countSb.Where(pgq.Expr("totp_secret ILIKE ?", "%"+*req.TotpSecret+"%"))
	}
	if req.TotpEnabled != nil {
		sb = sb.Where(pgq.Expr("totp_enabled = ?", *req.TotpEnabled))
		countSb = countSb.Where(pgq.Expr("totp_enabled = ?", *req.TotpEnabled))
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
	if req.RoleId != nil {
		sb = sb.Where(pgq.Expr("role_id = ?", *req.RoleId))
		countSb = countSb.Where(pgq.Expr("role_id = ?", *req.RoleId))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AdminFindListResp{List: []entity.Admin{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AdminFindListResp{List: []entity.Admin{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Admin](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AdminFindListResp{List: []entity.Admin{}, Count: total}
	}
	return &AdminFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *AdminRepoImpl) Create(ctx context.Context, admin *entity.Admin) bool {
	req := admin
	ib := pgq.Insert("admins").Columns(
		"username", "password", "nickname", "avatar", "sex", "phone", "email", "email_verified", "real_name", "id_card", "birthday", "introduction", "organization_id", "status", "tenant_id", "totp_secret", "totp_enabled", "last_login_ip", "last_login_at", "login_fail_count", "locked_until", "role_id", "remark", "extra",
	).Values(
		req.Username, req.Password, req.Nickname, req.Avatar, req.Sex, req.Phone, req.Email, req.EmailVerified, req.RealName, req.IdCard, req.Birthday, req.Introduction, req.OrganizationId, req.Status, req.TenantId, req.TotpSecret, req.TotpEnabled, req.LastLoginIp, req.LastLoginAt, req.LoginFailCount, req.LockedUntil, req.RoleId, req.Remark, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Admin])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *AdminRepoImpl) Update(ctx context.Context, admin *entity.Admin) bool {
	req := admin
	ub := pgq.Update("admins")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("username", req.Username)
	ub = ub.Set("password", req.Password)
	ub = ub.Set("nickname", req.Nickname)
	ub = ub.Set("avatar", req.Avatar)
	ub = ub.Set("sex", req.Sex)
	ub = ub.Set("phone", req.Phone)
	ub = ub.Set("email", req.Email)
	ub = ub.Set("email_verified", req.EmailVerified)
	ub = ub.Set("real_name", req.RealName)
	ub = ub.Set("id_card", req.IdCard)
	ub = ub.Set("birthday", req.Birthday)
	ub = ub.Set("introduction", req.Introduction)
	ub = ub.Set("organization_id", req.OrganizationId)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("totp_secret", req.TotpSecret)
	ub = ub.Set("totp_enabled", req.TotpEnabled)
	ub = ub.Set("last_login_ip", req.LastLoginIp)
	ub = ub.Set("last_login_at", req.LastLoginAt)
	ub = ub.Set("login_fail_count", req.LoginFailCount)
	ub = ub.Set("locked_until", req.LockedUntil)
	ub = ub.Set("role_id", req.RoleId)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Admin](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *AdminRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("admins")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
