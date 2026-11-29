package mq

import "context"

// Message 消息
type Message struct {
	Subject string // 主题
	Data    []byte // 消息体
}

// Handler 消息处理函数
type Handler func(msg *Message) error

// MessageQueue 消息队列抽象接口
type MessageQueue interface {
	// Publish 发布消息
	Publish(ctx context.Context, subject string, data []byte) error
	// Subscribe 订阅主题
	Subscribe(subject string, handler Handler) (Subscription, error)
	// QueueSubscribe 队列订阅（同一队列组只有一个消费者收到消息）
	QueueSubscribe(subject string, queue string, handler Handler) (Subscription, error)
	// Close 关闭连接
	Close() error
}

// Subscription 订阅句柄
type Subscription interface {
	// Unsubscribe 立即退订。JetStream 下这会**删除 durable consumer**，
	// 未 Ack 的消息连同消费位点一起消失 —— 只在真的想丢弃这个消费者时用。
	Unsubscribe() error

	// Drain 优雅退订：停止收新消息，把已经投递到本地、handler 还没跑完的
	// 消息处理干净后再断开，**保留** durable consumer 与消费位点。
	// 优雅关闭一律用它，见 internal/app/billing_events.go 的说明。
	Drain() error
}
