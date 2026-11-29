package usage_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// getServiceInstanceQuick 仅做存在性校验, 失败返回 nil
// 不依赖 service_instance_repo 的具体实现, 直接查 service_instances 表
func getServiceInstanceQuick(ctx context.Context, id int64) *entity.ServiceInstance {
	if id <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	sb := pgq.Select("*").From("service_instances").
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	res, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return res
}

// toUsageRecordInfo 把 entity.UsageRecord 转成 proto usage.UsageRecordInfo
// 由于字段类型不一致 (zeronull.Text vs string, JsonTime vs string, source 字符串 vs int32),
// 不使用 utils.Copy, 改为显式逐字段映射
func toUsageRecordInfo(e *entity.UsageRecord) *usage.UsageRecordInfo {
	if e == nil {
		return nil
	}
	info := &usage.UsageRecordInfo{
		Id:                e.Id,
		ServiceInstanceId: e.ServiceInstanceId,
		MetricCode:        e.MetricName, // 当前 schema 用 metric_name 存 code
		MetricName:        e.MetricName,
		UsageValue:        e.MetricValue,
		Unit:              string(e.Unit),
		UsageStart:        e.BillingPeriodStart.ToTime().Format("2006-01-02 15:04:05"),
		UsageEnd:          e.BillingPeriodEnd.ToTime().Format("2006-01-02 15:04:05"),
		CreatedAt:         e.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
	}
	if e.Billed {
		info.BillingStatus = repo.UsageBillingStatusBilled
	} else {
		info.BillingStatus = repo.UsageBillingStatusUnbilled
	}
	if iid := int64(e.InvoiceItemId); iid > 0 {
		info.InvoiceId = iid
	}
	switch string(e.Source) {
	case repo.UsageSourceManual:
		info.Source = repo.UsageSourceManualInt
	case "":
		info.Source = 0
	default:
		info.Source = repo.UsageSourceAuto
	}
	return info
}

func usageInstanceId(i *usage.UsageRecordInfo) int64 {
	if i == nil {
		return 0
	}
	return i.ServiceInstanceId
}

func usageTenantId(i *usage.UsageRecordInfo) int64 {
	if i == nil {
		return 0
	}
	return i.TenantId
}

// enrichUsageIdentities 补齐管理端用量列表的实例名、租户与归属用户。
//
// usage_records 表连 tenant_id 都没有（只有 service_instance_id），
// 所以列表里 tenant_id 恒为 0、service_instance_name / 租户名 / 用户名恒为空 ——
// 运营看到一堆用量却不知道是哪个实例、该算到哪家头上（本轮的「富化不一致」：
// 同一响应里 tenant_name 有值而 service_instance_name 空）。
//
// 走通用富化框架 repo.EnrichByID，每个关联=一次批量查、与页内行数无关：
//  1. 按 service_instance_id 一次查回实例名 + 归属 tenant_id（FindServiceInstanceRefs）；
//  2. 用第 1 步填好的 tenant_id 再按租户身份一次查回租户名 + 归属用户。
//
// 固定 2 条 SQL，limit=10 与 limit=50 持平，不是 N+1。
func enrichUsageIdentities(ctx context.Context, infos []*usage.UsageRecordInfo) {
	repo.EnrichByID(ctx, infos, usageInstanceId, repo.FindServiceInstanceRefs,
		func(i *usage.UsageRecordInfo, ref repo.ServiceInstanceRef) {
			i.ServiceInstanceName = ref.Name
			i.TenantId = ref.TenantId
		})
	repo.EnrichByID(ctx, infos, usageTenantId, repo.FindTenantIdentities,
		func(i *usage.UsageRecordInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
			i.UserId = id.UserId
			i.Username = id.Username
		})
}
