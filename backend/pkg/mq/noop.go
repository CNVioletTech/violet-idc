package mq

import "context"

// noopMQ 空实现，当消息队列未启用时使用
type noopMQ struct{}

type noopSub struct{}

func (s *noopSub) Unsubscribe() error { return nil }
func (s *noopSub) Drain() error       { return nil }

// NewNoop 创建空实现
func NewNoop() MessageQueue {
	return &noopMQ{}
}

func (n *noopMQ) Publish(_ context.Context, _ string, _ []byte) error { return nil }
func (n *noopMQ) Subscribe(_ string, _ Handler) (Subscription, error) { return &noopSub{}, nil }
func (n *noopMQ) QueueSubscribe(_ string, _ string, _ Handler) (Subscription, error) {
	return &noopSub{}, nil
}
func (n *noopMQ) Close() error { return nil }

// IsReal 判断一个 MessageQueue 是不是**真实**的消息队列（非 Noop / 非 nil）。
//
// 调用方靠它决定"事件发出去后还要不要内联兜底执行下游动作"。判据必须是
// 手上这个客户端本身，而不是配置项：配置说 enabled=true 但 NATS 连不上时，
// globals 会回落到 Noop（见 globals.Init），此时按配置判定会得出"MQ 可用"，
// 于是发布走 Noop 直接成功、没有任何订阅者消费、也不做内联兜底 ——
// 订单付了钱永远开不出资源，只能等对账补偿。
func IsReal(q MessageQueue) bool {
	if q == nil {
		return false
	}
	_, noop := q.(*noopMQ)
	return !noop
}
