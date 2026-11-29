// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/usage_record.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 usage_record_repo.go 文件（如果不存在）
//   2. 定义 UsageRecordRepo 接口并嵌入 UsageRecordRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 usage_record_repo.go 中实现该方法，接收者为 (*UsageRecordRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type UsageRecordRepo interface {
//       UsageRecordRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*UsageRecordWithRelations, error)  // 自定义方法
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

type UsageRecordFindListReq struct {
	Page               int32   `db:"page" json:"page"`
	Limit              int32   `db:"limit" json:"limit"`
	ServiceInstanceId  *int64  `db:"service_instance_id" json:"service_instance_id"`
	MetricName         *string `db:"metric_name" json:"metric_name"`
	MetricValue        *string `db:"metric_value" json:"metric_value"`
	Unit               *string `db:"unit" json:"unit"`
	BillingPeriodStart *int64  `db:"billing_period_start" json:"billing_period_start"`
	BillingPeriodEnd   *int64  `db:"billing_period_end" json:"billing_period_end"`
	Billed             *bool   `db:"billed" json:"billed"`
	InvoiceItemId      *int64  `db:"invoice_item_id" json:"invoice_item_id"`
	Source             *string `db:"source" json:"source"`
	RecordedAt         *int64  `db:"recorded_at" json:"recorded_at"`
}

type UsageRecordFindListResp struct {
	List  []entity.UsageRecord `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// UsageRecordRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 usage_record_repo.go 中的 UsageRecordRepo 接口
type UsageRecordRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.UsageRecord
	FindList(ctx context.Context, req *UsageRecordFindListReq) *UsageRecordFindListResp
	Create(ctx context.Context, usageRecord *entity.UsageRecord) bool
	Update(ctx context.Context, usageRecord *entity.UsageRecord) bool
	Delete(ctx context.Context, id int64) bool
}

// UsageRecordRepoImpl 仓储实现
type UsageRecordRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *UsageRecordRepoImpl) FindByID(ctx context.Context, id int64) *entity.UsageRecord {
	sb := pgq.Select("*").From("usage_records")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.UsageRecord](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *UsageRecordRepoImpl) FindList(ctx context.Context, req *UsageRecordFindListReq) *UsageRecordFindListResp {
	sb := pgq.Select("*").From("usage_records")
	countSb := pgq.Select("COUNT(*)").From("usage_records")
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.MetricName != nil && *req.MetricName != "" {
		sb = sb.Where(pgq.Expr("metric_name ILIKE ?", "%"+*req.MetricName+"%"))
		countSb = countSb.Where(pgq.Expr("metric_name ILIKE ?", "%"+*req.MetricName+"%"))
	}
	if req.MetricValue != nil && *req.MetricValue != "" {
		sb = sb.Where(pgq.Expr("metric_value::text ILIKE ?", "%"+*req.MetricValue+"%"))
		countSb = countSb.Where(pgq.Expr("metric_value::text ILIKE ?", "%"+*req.MetricValue+"%"))
	}
	if req.Unit != nil && *req.Unit != "" {
		sb = sb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
		countSb = countSb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
	}
	if req.BillingPeriodStart != nil {
		sb = sb.Where(pgq.Expr("billing_period_start = ?", *req.BillingPeriodStart))
		countSb = countSb.Where(pgq.Expr("billing_period_start = ?", *req.BillingPeriodStart))
	}
	if req.BillingPeriodEnd != nil {
		sb = sb.Where(pgq.Expr("billing_period_end = ?", *req.BillingPeriodEnd))
		countSb = countSb.Where(pgq.Expr("billing_period_end = ?", *req.BillingPeriodEnd))
	}
	if req.Billed != nil {
		sb = sb.Where(pgq.Expr("billed = ?", *req.Billed))
		countSb = countSb.Where(pgq.Expr("billed = ?", *req.Billed))
	}
	if req.InvoiceItemId != nil {
		sb = sb.Where(pgq.Expr("invoice_item_id = ?", *req.InvoiceItemId))
		countSb = countSb.Where(pgq.Expr("invoice_item_id = ?", *req.InvoiceItemId))
	}
	if req.Source != nil && *req.Source != "" {
		sb = sb.Where(pgq.Expr("source ILIKE ?", "%"+*req.Source+"%"))
		countSb = countSb.Where(pgq.Expr("source ILIKE ?", "%"+*req.Source+"%"))
	}
	if req.RecordedAt != nil {
		sb = sb.Where(pgq.Expr("recorded_at = ?", *req.RecordedAt))
		countSb = countSb.Where(pgq.Expr("recorded_at = ?", *req.RecordedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &UsageRecordFindListResp{List: []entity.UsageRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &UsageRecordFindListResp{List: []entity.UsageRecord{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.UsageRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &UsageRecordFindListResp{List: []entity.UsageRecord{}, Count: total}
	}
	return &UsageRecordFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *UsageRecordRepoImpl) Create(ctx context.Context, usageRecord *entity.UsageRecord) bool {
	req := usageRecord
	ib := pgq.Insert("usage_records").Columns(
		"service_instance_id", "metric_name", "metric_value", "unit", "billing_period_start", "billing_period_end", "billed", "invoice_item_id", "source", "raw_data", "recorded_at",
	).Values(
		req.ServiceInstanceId, req.MetricName, req.MetricValue, req.Unit, req.BillingPeriodStart, req.BillingPeriodEnd, req.Billed, req.InvoiceItemId, req.Source, req.RawData, req.RecordedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.UsageRecord])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *UsageRecordRepoImpl) Update(ctx context.Context, usageRecord *entity.UsageRecord) bool {
	req := usageRecord
	ub := pgq.Update("usage_records")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("metric_name", req.MetricName)
	ub = ub.Set("metric_value", req.MetricValue)
	ub = ub.Set("unit", req.Unit)
	ub = ub.Set("billing_period_start", req.BillingPeriodStart)
	ub = ub.Set("billing_period_end", req.BillingPeriodEnd)
	ub = ub.Set("billed", req.Billed)
	ub = ub.Set("invoice_item_id", req.InvoiceItemId)
	ub = ub.Set("source", req.Source)
	ub = ub.Set("raw_data", req.RawData)
	ub = ub.Set("recorded_at", req.RecordedAt)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.UsageRecord](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *UsageRecordRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("usage_records")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
