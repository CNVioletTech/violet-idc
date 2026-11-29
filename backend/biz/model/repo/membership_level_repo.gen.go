// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/membership_level.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 membership_level_repo.go 文件（如果不存在）
//   2. 定义 MembershipLevelRepo 接口并嵌入 MembershipLevelRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 membership_level_repo.go 中实现该方法，接收者为 (*MembershipLevelRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type MembershipLevelRepo interface {
//       MembershipLevelRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*MembershipLevelWithRelations, error)  // 自定义方法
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

type MembershipLevelFindListReq struct {
	Page             int32   `db:"page" json:"page"`
	Limit            int32   `db:"limit" json:"limit"`
	Level            *int32  `db:"level" json:"level"`
	Name             *string `db:"name" json:"name"`
	Discount         *string `db:"discount" json:"discount"`
	UpgradeThreshold *string `db:"upgrade_threshold" json:"upgrade_threshold"`
	Icon             *string `db:"icon" json:"icon"`
	Remark           *string `db:"remark" json:"remark"`
	Status           *int32  `db:"status" json:"status"`
}

type MembershipLevelFindListResp struct {
	List  []entity.MembershipLevel `db:"list" json:"list"`
	Count int64                    `db:"count" json:"count"`
}

// MembershipLevelRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 membership_level_repo.go 中的 MembershipLevelRepo 接口
type MembershipLevelRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.MembershipLevel
	FindList(ctx context.Context, req *MembershipLevelFindListReq) *MembershipLevelFindListResp
	Create(ctx context.Context, membershipLevel *entity.MembershipLevel) bool
	Update(ctx context.Context, membershipLevel *entity.MembershipLevel) bool
	Delete(ctx context.Context, id int64) bool
}

// MembershipLevelRepoImpl 仓储实现
type MembershipLevelRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *MembershipLevelRepoImpl) FindByID(ctx context.Context, id int64) *entity.MembershipLevel {
	sb := pgq.Select("*").From("membership_levels")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.MembershipLevel](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *MembershipLevelRepoImpl) FindList(ctx context.Context, req *MembershipLevelFindListReq) *MembershipLevelFindListResp {
	sb := pgq.Select("*").From("membership_levels")
	countSb := pgq.Select("COUNT(*)").From("membership_levels")
	if req.Level != nil {
		sb = sb.Where(pgq.Expr("level = ?", *req.Level))
		countSb = countSb.Where(pgq.Expr("level = ?", *req.Level))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Discount != nil && *req.Discount != "" {
		sb = sb.Where(pgq.Expr("discount::text ILIKE ?", "%"+*req.Discount+"%"))
		countSb = countSb.Where(pgq.Expr("discount::text ILIKE ?", "%"+*req.Discount+"%"))
	}
	if req.UpgradeThreshold != nil && *req.UpgradeThreshold != "" {
		sb = sb.Where(pgq.Expr("upgrade_threshold::text ILIKE ?", "%"+*req.UpgradeThreshold+"%"))
		countSb = countSb.Where(pgq.Expr("upgrade_threshold::text ILIKE ?", "%"+*req.UpgradeThreshold+"%"))
	}
	if req.Icon != nil && *req.Icon != "" {
		sb = sb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
		countSb = countSb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &MembershipLevelFindListResp{List: []entity.MembershipLevel{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &MembershipLevelFindListResp{List: []entity.MembershipLevel{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.MembershipLevel](ctx, globals.DB.Pool, sb)
	if !ok {
		return &MembershipLevelFindListResp{List: []entity.MembershipLevel{}, Count: total}
	}
	return &MembershipLevelFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *MembershipLevelRepoImpl) Create(ctx context.Context, membershipLevel *entity.MembershipLevel) bool {
	req := membershipLevel
	ib := pgq.Insert("membership_levels").Columns(
		"level", "name", "discount", "upgrade_threshold", "icon", "remark", "status",
	).Values(
		req.Level, req.Name, req.Discount, req.UpgradeThreshold, req.Icon, req.Remark, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.MembershipLevel])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *MembershipLevelRepoImpl) Update(ctx context.Context, membershipLevel *entity.MembershipLevel) bool {
	req := membershipLevel
	ub := pgq.Update("membership_levels")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("level", req.Level)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("discount", req.Discount)
	ub = ub.Set("upgrade_threshold", req.UpgradeThreshold)
	ub = ub.Set("icon", req.Icon)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.MembershipLevel](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *MembershipLevelRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("membership_levels")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
