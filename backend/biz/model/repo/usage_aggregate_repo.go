// 用量模块聚合仓储 - 跨 usage_records / service_instances / tenants / products 的领域查询
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// =============== 来源 / 计费状态 / 聚合类型 常量 ===============

// 用量记录来源（usage_records.source）
const (
	UsageSourceMeteringAPI = "metering_api" // 自动采集（云资源适配器）
	UsageSourceCronSync    = "cron_sync"    // 定时同步
	UsageSourceManual      = "manual"       // 管理员手动录入
)

// 来源 int32 → 字符串映射 (1自动采集 2手动录入)
const (
	UsageSourceAuto      int32 = 1
	UsageSourceManualInt int32 = 2
)

// 计费状态 (proto 层 billing_status: 1未计费 2已计费)
const (
	UsageBillingStatusUnbilled int32 = 1
	UsageBillingStatusBilled   int32 = 2
)

// 用量记录聚合类型 (architecture §2 Domain 8: aggregation_type)
const (
	UsageAggregationSum = "sum"
	UsageAggregationMax = "max"
	UsageAggregationAvg = "avg"
	UsageAggregationP95 = "p95"
)

// SupportedMetricCodes 已知 metric_code 白名单 (architecture §2 Domain 8 + §4.4)
var SupportedMetricCodes = map[string]bool{
	"cpu_hours":        true,
	"memory_gb_hours":  true,
	"bandwidth_gb":     true,
	"requests":         true,
	"storage_gb_hours": true,
}

// SupportedAggregationTypes 已知 aggregation_type 白名单
var SupportedAggregationTypes = map[string]bool{
	UsageAggregationSum: true,
	UsageAggregationMax: true,
	UsageAggregationAvg: true,
	UsageAggregationP95: true,
}

// IsSupportedMetricCode 判断 metric_code 是否在已知集合中
func IsSupportedMetricCode(code string) bool {
	return SupportedMetricCodes[code]
}

// IsSupportedAggregationType 判断 aggregation_type 是否在已知集合中
func IsSupportedAggregationType(t string) bool {
	if t == "" {
		return true // 允许为空, 默认 sum
	}
	return SupportedAggregationTypes[t]
}

// =============== 请求 / 响应类型 ===============

// ListUsageRecordReq 用户端用量记录列表请求
type ListUsageRecordReq struct {
	Page              int32   `json:"page"`
	Limit             int32   `json:"limit"`
	TenantId          *int64  `json:"tenant_id"`           // 由 service 层从上下文注入, 多租户隔离
	ServiceInstanceId *int64  `json:"service_instance_id"` // 服务实例ID筛选
	ProductId         *int64  `json:"product_id"`          // 商品ID筛选
	MetricCode        *string `json:"metric_code"`         // 指标编码（usage_records.metric_name 字段存）
	StartTime         *string `json:"start_time"`          // YYYY-MM-DD HH:mm:ss / RFC3339 / 都接受
	EndTime           *string `json:"end_time"`
}

// ListUsageRecordResp 用户端用量记录列表响应
type ListUsageRecordResp struct {
	List  []entity.UsageRecord `json:"list"`
	Count int64                `json:"count"`
}

// AdminListUsageRecordReq 管理端用量记录列表请求
type AdminListUsageRecordReq struct {
	Page              int32   `json:"page"`
	Limit             int32   `json:"limit"`
	TenantId          *int64  `json:"tenant_id"`
	UserId            *int64  `json:"user_id"`
	ServiceInstanceId *int64  `json:"service_instance_id"`
	ProductId         *int64  `json:"product_id"`
	MetricCode        *string `json:"metric_code"`
	BillingStatus     *int32  `json:"billing_status"` // 1未计费 2已计费
	Source            *int32  `json:"source"`         // 1自动 2手动
	StartTime         *string `json:"start_time"`
	EndTime           *string `json:"end_time"`
}

// AdminListUsageRecordResp 管理端用量记录列表响应
type AdminListUsageRecordResp struct {
	List  []entity.UsageRecord `json:"list"`
	Count int64                `json:"count"`
}

// AdminCreateUsageRecordReq 管理端手动录入用量记录请求 (聚合层)
type AdminCreateUsageRecordReq struct {
	ServiceInstanceId int64   `json:"service_instance_id"`
	MetricCode        string  `json:"metric_code"`
	MetricName        string  `json:"metric_name"`
	UsageValue        string  `json:"usage_value"`
	Unit              string  `json:"unit"`
	UsageStart        string  `json:"usage_start"`
	UsageEnd          string  `json:"usage_end"`
	Remark            *string `json:"remark"`
}

// SummaryByServiceInstanceReq 按服务实例聚合用量请求
type SummaryByServiceInstanceReq struct {
	ServiceInstanceId int64
	PeriodStart       time.Time
	PeriodEnd         time.Time
}

// MetricSummary 指标聚合结果
type MetricSummary struct {
	MetricCode    string `json:"metric_code" db:"metric_name"`
	Unit          string `json:"unit" db:"unit"`
	TotalQuantity string `json:"total_quantity" db:"total_quantity"`
	MaxQuantity   string `json:"max_quantity" db:"max_quantity"`
	AvgQuantity   string `json:"avg_quantity" db:"avg_quantity"`
	RecordCount   int64  `json:"record_count" db:"record_count"`
	UnbilledCount int64  `json:"unbilled_count" db:"unbilled_count"`
}

// SummaryByServiceInstanceResp 聚合结果
type SummaryByServiceInstanceResp struct {
	ServiceInstanceId int64           `json:"service_instance_id"`
	PeriodStart       time.Time       `json:"period_start"`
	PeriodEnd         time.Time       `json:"period_end"`
	Metrics           []MetricSummary `json:"metrics"`
}

// =============== 接口定义 ===============

// UsageRepo 用量聚合仓储接口
type UsageRepo interface {
	// 用户端: 列表查询
	ListUsageRecord(ctx context.Context, req *ListUsageRecordReq) *ListUsageRecordResp

	// 管理端: 列表查询
	AdminListUsageRecord(ctx context.Context, req *AdminListUsageRecordReq) *AdminListUsageRecordResp

	// 管理端: 手动录入用量
	AdminCreateUsageRecord(ctx context.Context, req *AdminCreateUsageRecordReq) (*entity.UsageRecord, bool)

	// 标记已计费 (写入 invoice_item_id 后)
	MarkBilled(ctx context.Context, id int64, invoiceItemID int64) bool

	// 单条查询
	GetByID(ctx context.Context, id int64) *entity.UsageRecord

	// 聚合: 按服务实例 + 时间窗 汇总
	SummaryByServiceInstance(ctx context.Context, req *SummaryByServiceInstanceReq) *SummaryByServiceInstanceResp
}

// NewUsageRepo 返回默认实现
func NewUsageRepo() UsageRepo {
	return &UsageRepoImpl{}
}

// UsageRepoImpl 用量聚合仓储实现
type UsageRepoImpl struct{}

var _ UsageRepo = (*UsageRepoImpl)(nil)

// =============== 内部工具 ===============

// parseTimeFlexible 接受多种时间字符串格式
func parseTimeFlexible(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// sourceFromInt32 (1自动 2手动) 映射到 usage_records.source
func sourceFromInt32(v int32) string {
	switch v {
	case UsageSourceAuto:
		return UsageSourceMeteringAPI
	case UsageSourceManualInt:
		return UsageSourceManual
	}
	return ""
}

// applyAdminFilters 把管理端筛选条件应用到 select / count 构建器
// 返回新的两个构建器（pgq 是值类型）
func applyAdminFilters(sb, countSb pgq.SelectBuilder, req *AdminListUsageRecordReq) (pgq.SelectBuilder, pgq.SelectBuilder) {
	// 通过 service_instances 表关联 tenant_id / user_id / product_id
	needJoin := req.TenantId != nil || req.UserId != nil || req.ProductId != nil
	if needJoin {
		sb = sb.JoinClause("INNER JOIN service_instances si ON si.id = ur.service_instance_id")
		countSb = countSb.JoinClause("INNER JOIN service_instances si ON si.id = ur.service_instance_id")
		if req.UserId != nil {
			sb = sb.JoinClause("INNER JOIN tenants t ON t.id = si.tenant_id")
			countSb = countSb.JoinClause("INNER JOIN tenants t ON t.id = si.tenant_id")
		}
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("si.tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("si.tenant_id = ?", *req.TenantId))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("t.user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("t.user_id = ?", *req.UserId))
	}
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("si.product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("si.product_id = ?", *req.ProductId))
	}
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("ur.service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("ur.service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.MetricCode != nil && *req.MetricCode != "" {
		sb = sb.Where(pgq.Expr("ur.metric_name = ?", *req.MetricCode))
		countSb = countSb.Where(pgq.Expr("ur.metric_name = ?", *req.MetricCode))
	}
	if req.BillingStatus != nil {
		switch *req.BillingStatus {
		case UsageBillingStatusBilled:
			sb = sb.Where(pgq.Expr("ur.billed = ?", true))
			countSb = countSb.Where(pgq.Expr("ur.billed = ?", true))
		case UsageBillingStatusUnbilled:
			sb = sb.Where(pgq.Expr("ur.billed = ?", false))
			countSb = countSb.Where(pgq.Expr("ur.billed = ?", false))
		}
	}
	if req.Source != nil {
		src := sourceFromInt32(*req.Source)
		if src != "" {
			sb = sb.Where(pgq.Expr("ur.source = ?", src))
			countSb = countSb.Where(pgq.Expr("ur.source = ?", src))
		}
	}
	if req.StartTime != nil && *req.StartTime != "" {
		if t, ok := parseTimeFlexible(*req.StartTime); ok {
			sb = sb.Where(pgq.Expr("ur.billing_period_start >= ?", t))
			countSb = countSb.Where(pgq.Expr("ur.billing_period_start >= ?", t))
		}
	}
	if req.EndTime != nil && *req.EndTime != "" {
		if t, ok := parseTimeFlexible(*req.EndTime); ok {
			sb = sb.Where(pgq.Expr("ur.billing_period_end <= ?", t))
			countSb = countSb.Where(pgq.Expr("ur.billing_period_end <= ?", t))
		}
	}
	return sb, countSb
}

// =============== 接口实现 ===============

// ListUsageRecord 用户端用量记录列表
// 按 service_instance_id + 时间区间 过滤；按 period_start (billing_period_start) DESC 排序
func (r *UsageRepoImpl) ListUsageRecord(ctx context.Context, req *ListUsageRecordReq) *ListUsageRecordResp {
	if req == nil {
		req = &ListUsageRecordReq{}
	}

	// 走 ClampPage：req.Page / req.Limit 是原样透传给 SQL OFFSET / LIMIT 的用户输入。
	// 原先只补了下界，上界完全不管——limit=1000000 就是一次全表扫描，
	// page 大到一定程度 (page-1)*limit 在 int32 里还会溢出成负 OFFSET。
	page, limit := postgres.ClampPage(req.Page, req.Limit)

	sb := pgq.Select("ur.*").From("usage_records ur")
	countSb := pgq.Select("COUNT(*)").From("usage_records ur")

	needJoin := req.TenantId != nil || req.ProductId != nil
	if needJoin {
		sb = sb.JoinClause("INNER JOIN service_instances si ON si.id = ur.service_instance_id")
		countSb = countSb.JoinClause("INNER JOIN service_instances si ON si.id = ur.service_instance_id")
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("si.tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("si.tenant_id = ?", *req.TenantId))
	}
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("si.product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("si.product_id = ?", *req.ProductId))
	}
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("ur.service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("ur.service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.MetricCode != nil && *req.MetricCode != "" {
		sb = sb.Where(pgq.Expr("ur.metric_name = ?", *req.MetricCode))
		countSb = countSb.Where(pgq.Expr("ur.metric_name = ?", *req.MetricCode))
	}
	if req.StartTime != nil && *req.StartTime != "" {
		if t, ok := parseTimeFlexible(*req.StartTime); ok {
			sb = sb.Where(pgq.Expr("ur.billing_period_start >= ?", t))
			countSb = countSb.Where(pgq.Expr("ur.billing_period_start >= ?", t))
		}
	}
	if req.EndTime != nil && *req.EndTime != "" {
		if t, ok := parseTimeFlexible(*req.EndTime); ok {
			sb = sb.Where(pgq.Expr("ur.billing_period_end <= ?", t))
			countSb = countSb.Where(pgq.Expr("ur.billing_period_end <= ?", t))
		}
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListUsageRecordResp{List: []entity.UsageRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "ListUsageRecord count failed: %v", err)
		return &ListUsageRecordResp{List: []entity.UsageRecord{}, Count: 0}
	}

	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("ur.billing_period_start DESC", "ur.id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.UsageRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListUsageRecordResp{List: []entity.UsageRecord{}, Count: total}
	}
	return &ListUsageRecordResp{List: list, Count: total}
}

// AdminListUsageRecord 管理端列表查询
func (r *UsageRepoImpl) AdminListUsageRecord(ctx context.Context, req *AdminListUsageRecordReq) *AdminListUsageRecordResp {
	if req == nil {
		req = &AdminListUsageRecordReq{}
	}

	// 走 ClampPage：req.Page / req.Limit 是原样透传给 SQL OFFSET / LIMIT 的用户输入。
	// 原先只补了下界，上界完全不管——limit=1000000 就是一次全表扫描，
	// page 大到一定程度 (page-1)*limit 在 int32 里还会溢出成负 OFFSET。
	page, limit := postgres.ClampPage(req.Page, req.Limit)

	sb := pgq.Select("ur.*").From("usage_records ur")
	countSb := pgq.Select("COUNT(*)").From("usage_records ur")

	sb, countSb = applyAdminFilters(sb, countSb, req)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AdminListUsageRecordResp{List: []entity.UsageRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "AdminListUsageRecord count failed: %v", err)
		return &AdminListUsageRecordResp{List: []entity.UsageRecord{}, Count: 0}
	}

	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("ur.billing_period_start DESC", "ur.id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.UsageRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AdminListUsageRecordResp{List: []entity.UsageRecord{}, Count: total}
	}
	return &AdminListUsageRecordResp{List: list, Count: total}
}

// AdminCreateUsageRecord 管理员手动录入用量记录
// 该方法假设上层已校验 metric_code、period 等业务约束
func (r *UsageRepoImpl) AdminCreateUsageRecord(ctx context.Context, req *AdminCreateUsageRecordReq) (*entity.UsageRecord, bool) {
	if req == nil {
		return nil, false
	}
	startT, ok := parseTimeFlexible(req.UsageStart)
	if !ok {
		hlog.CtxWarnf(ctx, "AdminCreateUsageRecord: invalid usage_start %q", req.UsageStart)
		return nil, false
	}
	endT, ok := parseTimeFlexible(req.UsageEnd)
	if !ok {
		hlog.CtxWarnf(ctx, "AdminCreateUsageRecord: invalid usage_end %q", req.UsageEnd)
		return nil, false
	}
	if !endT.After(startT) {
		hlog.CtxWarnf(ctx, "AdminCreateUsageRecord: usage_end must be after usage_start")
		return nil, false
	}

	source := UsageSourceManual
	now := time.Now()

	var newID int64
	err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO usage_records
			(service_instance_id, metric_name, metric_value, unit,
			 billing_period_start, billing_period_end,
			 billed, source, recorded_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, false, $7, $8, $8)
		 RETURNING id`,
		req.ServiceInstanceId,
		req.MetricCode, // 当前 schema 没有独立 metric_code 字段, 用 metric_name 列存储 code
		req.UsageValue,
		req.Unit,
		startT,
		endT,
		source,
		now,
	).Scan(&newID)
	if err != nil {
		hlog.CtxErrorf(ctx, "AdminCreateUsageRecord insert failed: %v", err)
		return nil, false
	}

	created := r.GetByID(ctx, newID)
	if created == nil {
		// fallback: 返回最少必要字段
		return &entity.UsageRecord{
			Id:                 newID,
			ServiceInstanceId:  req.ServiceInstanceId,
			MetricName:         req.MetricCode,
			MetricValue:        req.UsageValue,
			Unit:               toZeroNullText(req.Unit),
			BillingPeriodStart: types.JsonTime(startT),
			BillingPeriodEnd:   types.JsonTime(endT),
			Billed:             false,
			Source:             toZeroNullText(source),
			RecordedAt:         types.JsonTime(now),
			CreatedAt:          types.JsonTime(now),
		}, true
	}
	return created, true
}

// MarkBilled 在出账后将用量记录标记为已计费，并关联 invoice_item_id
func (r *UsageRepoImpl) MarkBilled(ctx context.Context, id int64, invoiceItemID int64) bool {
	ub := pgq.Update("usage_records").
		Set("billed", true).
		Set("invoice_item_id", invoiceItemID).
		Where(pgq.Expr("id = ?", id))
	// usage_records 表没有 updated_at 列, 不要走 postgres.Update (会自动 set updated_at)
	sqlStr, args, err := ub.SQL()
	if err != nil {
		hlog.CtxErrorf(ctx, "MarkBilled build failed: %v", err)
		return false
	}
	if _, err := globals.DB.Pool.Exec(ctx, sqlStr, args...); err != nil {
		hlog.CtxErrorf(ctx, "MarkBilled exec failed: %v", err)
		return false
	}
	return true
}

// GetByID 单条查询
func (r *UsageRepoImpl) GetByID(ctx context.Context, id int64) *entity.UsageRecord {
	sb := pgq.Select("*").From("usage_records").Where(pgq.Expr("id = ?", id))
	res, ok := postgres.Get[entity.UsageRecord](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return res
}

// SummaryByServiceInstance 按服务实例 + 计费周期窗口 汇总
// 返回每个 metric 的 sum / max / avg / count / 未计费数
func (r *UsageRepoImpl) SummaryByServiceInstance(ctx context.Context, req *SummaryByServiceInstanceReq) *SummaryByServiceInstanceResp {
	if req == nil || req.ServiceInstanceId <= 0 {
		return nil
	}
	if !req.PeriodEnd.After(req.PeriodStart) {
		return nil
	}

	resp := &SummaryByServiceInstanceResp{
		ServiceInstanceId: req.ServiceInstanceId,
		PeriodStart:       req.PeriodStart,
		PeriodEnd:         req.PeriodEnd,
		Metrics:           []MetricSummary{},
	}

	const q = `
SELECT
  metric_name AS metric_code,
  COALESCE(MAX(unit), '') AS unit,
  COALESCE(SUM(metric_value)::text, '0') AS total_quantity,
  COALESCE(MAX(metric_value)::text, '0') AS max_quantity,
  COALESCE(AVG(metric_value)::text, '0') AS avg_quantity,
  COUNT(*)::bigint AS record_count,
  COALESCE(SUM(CASE WHEN billed = false THEN 1 ELSE 0 END), 0)::bigint AS unbilled_count
FROM usage_records
WHERE service_instance_id = $1
  AND billing_period_start >= $2
  AND billing_period_end <= $3
GROUP BY metric_name
ORDER BY metric_name ASC
`
	rows, err := globals.DB.Pool.Query(ctx, q, req.ServiceInstanceId, req.PeriodStart, req.PeriodEnd)
	if err != nil {
		hlog.CtxErrorf(ctx, "SummaryByServiceInstance query failed: %v", err)
		return resp
	}
	defer rows.Close()

	for rows.Next() {
		var m MetricSummary
		if err := rows.Scan(
			&m.MetricCode,
			&m.Unit,
			&m.TotalQuantity,
			&m.MaxQuantity,
			&m.AvgQuantity,
			&m.RecordCount,
			&m.UnbilledCount,
		); err != nil {
			hlog.CtxErrorf(ctx, "SummaryByServiceInstance scan failed: %v", err)
			continue
		}
		// 修正数值精度，去掉多余 0
		m.TotalQuantity = trimNumeric(m.TotalQuantity)
		m.MaxQuantity = trimNumeric(m.MaxQuantity)
		m.AvgQuantity = trimNumeric(m.AvgQuantity)
		resp.Metrics = append(resp.Metrics, m)
	}
	return resp
}

// trimNumeric: 把 "10.000000" 这样的尾随 0 去掉，仅美化展示
func trimNumeric(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-" {
		return "0"
	}
	// 校验仍是合法数字, 不合法则原样返回
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return s
	}
	return s
}

// toZeroNullText 把 string 转为 zeronull.Text (entity 字段类型)
func toZeroNullText(s string) zeronull.Text {
	return zeronull.Text(s)
}
