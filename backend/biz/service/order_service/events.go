package order_service

import (
	"Printf/backend_template/pkg/live"
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/mq"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// publishOrderEvent 发布订单领域事件（order.created / order.paid）。
// 返回 true 仅当事件确实投递到了真实 MQ（NATS）；MQ 关闭(Noop) 或发布失败均返回 false，
// 由调用方据此决定是否内联兜底下游动作（如开通）。
//
// 说明：NATS Core 是 at-most-once，发布失败意味着消息没送达、不会有订阅者消费，
// 因此发布失败时内联兜底不会与订阅者重复执行（renew/upgrade 非幂等，重复即资损）。
// 残留缺口：发布成功但消息在重连/慢消费者窗口被丢弃，仍会漏开通——那需要
// JetStream 持久化 + 对账补偿，属独立改造，见 architecture 附录。
func publishOrderEvent(ctx context.Context, subject string, ord *entity.Order, payMethod string) bool {
	// 页面实时刷新信号，与 MQ 是否启用无关
	live.Notify(live.ModuleOrders, ord.TenantId, ord.Id)
	if !mqEnabled() {
		return false
	}
	envelope, err := mq.NewEventEnvelope(subject, subject, "order_service", "", mq.OrderEventPayload{
		OrderId:       ord.Id,
		OrderNo:       ord.OrderNo,
		TenantId:      ord.TenantId,
		OrderType:     ord.Type,
		PayableAmount: ord.PayableAmount,
		PayMethod:     payMethod,
	})
	if err != nil {
		hlog.CtxWarnf(ctx, "build %s event failed: %v", subject, err)
		return false
	}
	if err := mq.PublishEnvelope(ctx, globals.MQClient, envelope); err != nil {
		hlog.CtxWarnf(ctx, "publish %s event failed: %v", subject, err)
		return false
	}
	return true
}

// mqEnabled 判断 MQ 是否为真实实现（NATS）。
// 关闭时（Noop）事件不会被任何订阅者消费，调用方应同步内联执行下游动作。
//
// 判的是**手上这个客户端**而不是 globals.Cfg.MQ.Enabled：配置里写着 enabled=true、
// 但启动时 NATS 连不上（地址错、服务没起、JetStream 未开）时 globals 会回落成
// Noop 客户端。按配置判定的话这里会说"MQ 可用"，于是 publishOrderEvent 往 Noop
// 上发一条必定成功的消息、返回 delivered=true，调用方据此**跳过内联开通兜底** ——
// 而 Noop 没有任何订阅者，这单付了钱永远开不出资源，只能等 3 分钟后的对账补偿。
func mqEnabled() bool {
	return mq.IsReal(globals.MQClient)
}
