package plugin

import (
	"context"
	"errors"
	"time"
)

// ErrUpstreamBusy 同一个上游账号正在处理别的开通，这次排队没排到、也没发到上游。
// 执行器见到它把任务放回队列，不算失败次数。
var ErrUpstreamBusy = errors.New("同一个上游账号正在处理别的开通，排队中")

// UpstreamQueue 执行器交给渠道的排队约定：有些上游同一个账号只能一单一单地办（例如只有一个购物车），
// 渠道在自己里面排队，靠它告诉执行器「在等」和「排到了」。都可以不填。
type UpstreamQueue struct {
	// MaxWait 最多等多久，0 = 渠道自己的默认值。
	MaxWait time.Duration
	// OnWait 要开始等了：到这时还什么都没发到上游。
	OnWait func()
	// OnReady 等到了、马上要发到上游。返回 false = 这条任务已经不归这次执行，不要再发。没等过不会调。
	OnReady func() bool
}

type upstreamQueueKey struct{}

// WithUpstreamQueue 把排队约定放进 ctx。
func WithUpstreamQueue(ctx context.Context, q UpstreamQueue) context.Context {
	return context.WithValue(ctx, upstreamQueueKey{}, q)
}

// UpstreamQueueFrom 取排队约定；没有时返回零值。
func UpstreamQueueFrom(ctx context.Context) UpstreamQueue {
	q, _ := ctx.Value(upstreamQueueKey{}).(UpstreamQueue)
	return q
}
