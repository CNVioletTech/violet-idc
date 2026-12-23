// OperationRecord 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// OperationRecordRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type OperationRecordRepo interface {
	OperationRecordRepoBase // 嵌入 operation_record_repo.gen.go 中自动生成的 CRUD 方法

	// FindForAdmin 后台「操作日志」列表：url 条件只比对路径，不比对 ? 后面的参数
	FindForAdmin(ctx context.Context, req *OperationRecordFindListReq) *OperationRecordFindListResp
}

// NewOperationRecordRepo 返回默认的仓储实现
// 实现来自 operation_record_repo.gen.go
func NewOperationRecordRepo() OperationRecordRepo {
	return &OperationRecordRepoImpl{}
}

// 验证 OperationRecordRepoImpl 实现了 OperationRecordRepo 接口
var _ OperationRecordRepo = (*OperationRecordRepoImpl)(nil)

// FindForAdmin 后台「操作日志」分页列表，只支持页面上用得到的几个条件。
//
// 和 FindList 的差别是 url 条件：列表给出去时 ? 后面的参数会打码，
// 查询也只比对路径部分，和看到的保持一致。
func (r *OperationRecordRepoImpl) FindForAdmin(ctx context.Context, req *OperationRecordFindListReq) *OperationRecordFindListResp {
	sb := pgq.Select("*").From("operation_records")
	countSb := pgq.Select("COUNT(*)").From("operation_records")
	where := func(sql string, arg any) {
		sb = sb.Where(pgq.Expr(sql, arg))
		countSb = countSb.Where(pgq.Expr(sql, arg))
	}
	like := func(col string, v *string) {
		if v != nil && *v != "" {
			where(col+" ILIKE ?", "%"+*v+"%")
		}
	}
	if req.UserId != nil {
		where("user_id = ?", *req.UserId)
	}
	like("module", req.Module)
	if req.Url != nil && *req.Url != "" {
		where("split_part(url, chr(63), 1) ILIKE ?", "%"+*req.Url+"%") // chr(63) 是问号，直接写会被当成占位符
	}
	like("request_method", req.RequestMethod)
	if req.Status != nil {
		where("status = ?", *req.Status)
	}
	if req.TenantId != nil {
		where("tenant_id = ?", *req.TenantId)
	}

	resp := &OperationRecordFindListResp{List: []entity.OperationRecord{}}
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return resp
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&resp.Count); err != nil {
		return resp
	}
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(int64(page-1) * int64(limit)))
	if list, ok := postgres.Select[entity.OperationRecord](ctx, globals.DB.Pool, sb); ok {
		resp.List = list
	}
	return resp
}
