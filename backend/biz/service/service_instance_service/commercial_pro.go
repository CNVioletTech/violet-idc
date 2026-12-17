package service_instance_service

// 开通链路上的商业版联动：电子合同、开放供货 API 的 OEM 回调。社区版见 commercial_community.go。

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/contract_service"
	"Printf/backend_template/biz/service/oem_webhook"
)

// generateContract 订单履约成功后生成待签合同（按 order_id 幂等，失败不阻塞）。
func generateContract(ctx context.Context, orderID int64) {
	contract_service.GenerateForOrder(ctx, orderID)
}

// emitInstanceChanged 开通 / 续费 / 变配完成：写下游代理商的回调投递队列。
func emitInstanceChanged(ctx context.Context, si *entity.ServiceInstance, changeType string, orderID int64) {
	event := oem_webhook.EventInstanceActivated
	if changeType == "renew" {
		event = oem_webhook.EventInstanceRenewed
	}
	oem_webhook.Emit(ctx, si.TenantId, event, map[string]any{
		"event":         event,
		"instance_id":   si.Id,
		"identifier":    string(si.Identifier),
		"name":          si.Name,
		"product_id":    si.ProductId,
		"status":        si.Status,
		"change_type":   changeType,
		"order_id":      orderID,
		"billing_cycle": string(si.BillingCycle),
		"expires_at":    time.Time(si.ExpiresAt).Format(time.RFC3339),
		"occurred_at":   time.Now().Format(time.RFC3339),
	})
}
