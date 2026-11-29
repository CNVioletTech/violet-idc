// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/log.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 log_repo.go 文件（如果不存在）
//   2. 定义 LogRepo 接口并嵌入 LogRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 log_repo.go 中实现该方法，接收者为 (*LogRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type LogRepo interface {
//       LogRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*LogWithRelations, error)  // 自定义方法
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

type LogFindListReq struct {
	Page    int32   `db:"page" json:"page"`
	Limit   int32   `db:"limit" json:"limit"`
	UserId  *int64  `db:"user_id" json:"user_id"`
	AdminId *int64  `db:"admin_id" json:"admin_id"`
	Ip      *string `db:"ip" json:"ip"`
	Method  *string `db:"method" json:"method"`
	Route   *string `db:"route" json:"route"`
}

type LogFindListResp struct {
	List  []entity.Log `db:"list" json:"list"`
	Count int64        `db:"count" json:"count"`
}

// LogRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 log_repo.go 中的 LogRepo 接口
type LogRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Log
	FindByRequestId(ctx context.Context, requestId string) *entity.Log
	FindList(ctx context.Context, req *LogFindListReq) *LogFindListResp
	Create(ctx context.Context, log *entity.Log) bool
	Update(ctx context.Context, log *entity.Log) bool
	Delete(ctx context.Context, id int64) bool
}

// LogRepoImpl 仓储实现
type LogRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *LogRepoImpl) FindByID(ctx context.Context, id int64) *entity.Log {
	sb := pgq.Select("*").From("log")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Log](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByRequestId 根据 request_id 查询单条记录
func (r *LogRepoImpl) FindByRequestId(ctx context.Context, requestId string) *entity.Log {
	sb := pgq.Select("*").From("log")
	sb = sb.Where(pgq.Expr("request_id = ?", requestId))
	result, ok := postgres.Get[entity.Log](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *LogRepoImpl) FindList(ctx context.Context, req *LogFindListReq) *LogFindListResp {
	sb := pgq.Select("*").From("log")
	countSb := pgq.Select("COUNT(*)").From("log")
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.AdminId != nil {
		sb = sb.Where(pgq.Expr("admin_id = ?", *req.AdminId))
		countSb = countSb.Where(pgq.Expr("admin_id = ?", *req.AdminId))
	}
	if req.Ip != nil && *req.Ip != "" {
		sb = sb.Where(pgq.Expr("ip::text ILIKE ?", "%"+*req.Ip+"%"))
		countSb = countSb.Where(pgq.Expr("ip::text ILIKE ?", "%"+*req.Ip+"%"))
	}
	if req.Method != nil && *req.Method != "" {
		sb = sb.Where(pgq.Expr("method ILIKE ?", "%"+*req.Method+"%"))
		countSb = countSb.Where(pgq.Expr("method ILIKE ?", "%"+*req.Method+"%"))
	}
	if req.Route != nil && *req.Route != "" {
		sb = sb.Where(pgq.Expr("route ILIKE ?", "%"+*req.Route+"%"))
		countSb = countSb.Where(pgq.Expr("route ILIKE ?", "%"+*req.Route+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &LogFindListResp{List: []entity.Log{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &LogFindListResp{List: []entity.Log{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Log](ctx, globals.DB.Pool, sb)
	if !ok {
		return &LogFindListResp{List: []entity.Log{}, Count: total}
	}
	return &LogFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *LogRepoImpl) Create(ctx context.Context, log *entity.Log) bool {
	req := log
	ib := pgq.Insert("log").Columns(
		"request_id", "user_id", "admin_id", "ip", "method", "route", "headers", "request", "response",
	).Values(
		req.RequestId, req.UserId, req.AdminId, req.Ip, req.Method, req.Route, req.Headers, req.Request, req.Response,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Log])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *LogRepoImpl) Update(ctx context.Context, log *entity.Log) bool {
	req := log
	ub := pgq.Update("log")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("request_id", req.RequestId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("admin_id", req.AdminId)
	ub = ub.Set("ip", req.Ip)
	ub = ub.Set("method", req.Method)
	ub = ub.Set("route", req.Route)
	ub = ub.Set("headers", req.Headers)
	ub = ub.Set("request", req.Request)
	ub = ub.Set("response", req.Response)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Log](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *LogRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("log")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
