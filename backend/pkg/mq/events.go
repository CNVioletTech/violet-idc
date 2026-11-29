package mq

// OrderEventPayload 是 order.created / order.paid 事件的负载。
// 由 order_service 发布，provisioning（service_instance_service）消费。
type OrderEventPayload struct {
	OrderId       int64  `json:"order_id"`
	OrderNo       string `json:"order_no"`
	TenantId      int64  `json:"tenant_id"`
	OrderType     string `json:"order_type"`
	PayableAmount string `json:"payable_amount"`
	PayMethod     string `json:"pay_method,omitempty"`
}

// ServiceEventPayload 是 service.activated 等服务实例事件的负载。
type ServiceEventPayload struct {
	ServiceInstanceId int64  `json:"service_instance_id"`
	TenantId          int64  `json:"tenant_id"`
	ProductId         int64  `json:"product_id"`
	OrderId           int64  `json:"order_id,omitempty"`
	ChangeType        string `json:"change_type"` // purchase/renew/upgrade/downgrade
}
