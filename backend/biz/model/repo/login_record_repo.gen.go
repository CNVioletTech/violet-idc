// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/login_record.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 login_record_repo.go 文件（如果不存在）
//   2. 定义 LoginRecordRepo 接口并嵌入 LoginRecordRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 login_record_repo.go 中实现该方法，接收者为 (*LoginRecordRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type LoginRecordRepo interface {
//       LoginRecordRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*LoginRecordWithRelations, error)  // 自定义方法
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

type LoginRecordFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	AdminId     *int64  `db:"admin_id" json:"admin_id"`
	Username    *string `db:"username" json:"username"`
	Os          *string `db:"os" json:"os"`
	Device      *string `db:"device" json:"device"`
	Browser     *string `db:"browser" json:"browser"`
	Ip          *string `db:"ip" json:"ip"`
	LoginType   *int32  `db:"login_type" json:"login_type"`
	Comments    *string `db:"comments" json:"comments"`
	TenantId    *int64  `db:"tenant_id" json:"tenant_id"`
	Result      *int32  `db:"result" json:"result"`
	FailReason  *string `db:"fail_reason" json:"fail_reason"`
	SubjectType *string `db:"subject_type" json:"subject_type"`
}

type LoginRecordFindListResp struct {
	List  []entity.LoginRecord `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// LoginRecordRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 login_record_repo.go 中的 LoginRecordRepo 接口
type LoginRecordRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.LoginRecord
	FindList(ctx context.Context, req *LoginRecordFindListReq) *LoginRecordFindListResp
	Create(ctx context.Context, loginRecord *entity.LoginRecord) bool
	Update(ctx context.Context, loginRecord *entity.LoginRecord) bool
	Delete(ctx context.Context, id int64) bool
}

// LoginRecordRepoImpl 仓储实现
type LoginRecordRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *LoginRecordRepoImpl) FindByID(ctx context.Context, id int64) *entity.LoginRecord {
	sb := pgq.Select("*").From("login_records")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.LoginRecord](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *LoginRecordRepoImpl) FindList(ctx context.Context, req *LoginRecordFindListReq) *LoginRecordFindListResp {
	sb := pgq.Select("*").From("login_records")
	countSb := pgq.Select("COUNT(*)").From("login_records")
	if req.AdminId != nil {
		sb = sb.Where(pgq.Expr("admin_id = ?", *req.AdminId))
		countSb = countSb.Where(pgq.Expr("admin_id = ?", *req.AdminId))
	}
	if req.Username != nil && *req.Username != "" {
		sb = sb.Where(pgq.Expr("username ILIKE ?", "%"+*req.Username+"%"))
		countSb = countSb.Where(pgq.Expr("username ILIKE ?", "%"+*req.Username+"%"))
	}
	if req.Os != nil && *req.Os != "" {
		sb = sb.Where(pgq.Expr("os ILIKE ?", "%"+*req.Os+"%"))
		countSb = countSb.Where(pgq.Expr("os ILIKE ?", "%"+*req.Os+"%"))
	}
	if req.Device != nil && *req.Device != "" {
		sb = sb.Where(pgq.Expr("device ILIKE ?", "%"+*req.Device+"%"))
		countSb = countSb.Where(pgq.Expr("device ILIKE ?", "%"+*req.Device+"%"))
	}
	if req.Browser != nil && *req.Browser != "" {
		sb = sb.Where(pgq.Expr("browser ILIKE ?", "%"+*req.Browser+"%"))
		countSb = countSb.Where(pgq.Expr("browser ILIKE ?", "%"+*req.Browser+"%"))
	}
	if req.Ip != nil && *req.Ip != "" {
		sb = sb.Where(pgq.Expr("ip::text ILIKE ?", "%"+*req.Ip+"%"))
		countSb = countSb.Where(pgq.Expr("ip::text ILIKE ?", "%"+*req.Ip+"%"))
	}
	if req.LoginType != nil {
		sb = sb.Where(pgq.Expr("login_type = ?", *req.LoginType))
		countSb = countSb.Where(pgq.Expr("login_type = ?", *req.LoginType))
	}
	if req.Comments != nil && *req.Comments != "" {
		sb = sb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
		countSb = countSb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Result != nil {
		sb = sb.Where(pgq.Expr("result = ?", *req.Result))
		countSb = countSb.Where(pgq.Expr("result = ?", *req.Result))
	}
	if req.FailReason != nil && *req.FailReason != "" {
		sb = sb.Where(pgq.Expr("fail_reason ILIKE ?", "%"+*req.FailReason+"%"))
		countSb = countSb.Where(pgq.Expr("fail_reason ILIKE ?", "%"+*req.FailReason+"%"))
	}
	if req.SubjectType != nil && *req.SubjectType != "" {
		sb = sb.Where(pgq.Expr("subject_type ILIKE ?", "%"+*req.SubjectType+"%"))
		countSb = countSb.Where(pgq.Expr("subject_type ILIKE ?", "%"+*req.SubjectType+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &LoginRecordFindListResp{List: []entity.LoginRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &LoginRecordFindListResp{List: []entity.LoginRecord{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.LoginRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &LoginRecordFindListResp{List: []entity.LoginRecord{}, Count: total}
	}
	return &LoginRecordFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *LoginRecordRepoImpl) Create(ctx context.Context, loginRecord *entity.LoginRecord) bool {
	req := loginRecord
	ib := pgq.Insert("login_records").Columns(
		"admin_id", "username", "os", "device", "browser", "ip", "login_type", "comments", "tenant_id", "result", "fail_reason", "subject_type",
	).Values(
		req.AdminId, req.Username, req.Os, req.Device, req.Browser, req.Ip, req.LoginType, req.Comments, req.TenantId, req.Result, req.FailReason, req.SubjectType,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.LoginRecord])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *LoginRecordRepoImpl) Update(ctx context.Context, loginRecord *entity.LoginRecord) bool {
	req := loginRecord
	ub := pgq.Update("login_records")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("admin_id", req.AdminId)
	ub = ub.Set("username", req.Username)
	ub = ub.Set("os", req.Os)
	ub = ub.Set("device", req.Device)
	ub = ub.Set("browser", req.Browser)
	ub = ub.Set("ip", req.Ip)
	ub = ub.Set("login_type", req.LoginType)
	ub = ub.Set("comments", req.Comments)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("result", req.Result)
	ub = ub.Set("fail_reason", req.FailReason)
	ub = ub.Set("subject_type", req.SubjectType)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.LoginRecord](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *LoginRecordRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("login_records")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
