package mq

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"Printf/backend_template/pkg/alert"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/nats-io/nats.go"
)

// NATS 驱动走 **JetStream**（持久化 + at-least-once），不再用 Core NATS。
//
// 为什么必须换：Core NATS 是 at-most-once —— 消息只发给"此刻正连着的订阅者"，
// 服务重启、网络抖动、慢消费者被踢，消息直接丢，且发布方 `conn.Publish` 只是把
// 字节塞进本地缓冲就返回，服务端有没有收到根本不知道。order.paid 走这条路就是
// 「钱扣了、资源没开」，只能靠 provision_reconcile 对账兜底。
//
// 现在：
//   - Publish 用 js.Publish 等服务端 ack，发布失败调用方立刻拿到 error；
//   - Subscribe/QueueSubscribe 用 **durable consumer + 手动 Ack**：处理成功才 Ack，
//     handler 返回 error 就 Nak 重投，重投到 MaxDeliver 次仍失败则投进死信主题
//     dlq.<原主题> 并打 Error 日志，不再无声丢弃（原来是 `_ = handler(...)`）。
const (
	// streamName JetStream 流名，覆盖 subjects.go 里全部主题的一级前缀 + 死信。
	streamName = "SMART"
	// maxDeliver 单条消息最多投递次数，超过进死信。
	//
	// 与 ackWait 一起决定了「订阅方可以离线多久而不丢消息」：
	// ackWait × maxDeliver。原来是 30s × 5 = 2.5 分钟 —— 一次滚动发布、
	// 一次 OOM 重启、一次几分钟的网络分区都超过它，而超限的消息是被服务端
	// **静默丢弃**的：没有 Ack 就没人走到 wrapWith 里那段投死信的代码，
	// 消息既不在流里也不在死信里，事后连"丢了什么"都查不出来。
	// 20 × 2m = 40 分钟，覆盖任何正常的发布/故障恢复窗口。
	//
	// 调大的代价只在**真正处理不了**的消息上：它要 40 分钟才进死信
	// （原来 2.5 分钟）。而那类消息本来就要人工处置，早 37 分钟进死信没有价值。
	maxDeliver = 20
	// dlqPrefix 死信主题前缀，流内 subject 为 dlq.>
	dlqPrefix = "dlq."
	// ackWait 消费者未 Ack 的重投等待时间。
	//
	// 2 分钟而不是 30 秒：这个值同时是「handler 最长允许跑多久」。开通、出账
	// 这类 handler 会调渠道 API，30s 内没跑完 JetStream 就认定投递失败并重投，
	// 于是同一条 order.paid 被并发处理两次 —— 幂等做得再好也是白白的双份负载，
	// 做得不好就是开两台机器。
	ackWait = 2 * time.Minute
)

// 注意：改这两个常量只对**新建的** consumer 生效。ensureConsumer 刻意不
// UpdateConsumer（理由见该函数注释），存量部署上已经建好的 durable consumer
// 会继续用旧的 30s × 5。要让存量生效，需由运维停掉订阅方后删除 consumer
// （nats consumer rm SMART <durable>）再重启，位点会从流的起点重放，
// 或用 `nats consumer edit` 就地改这两个字段。

// streamSubjects 是 SMART 流承载的主题集合。
//
// 用一级前缀通配（notification.>）而不是逐条列举：subjects.go 新增一个同前缀主题
// 时不必同步改这里，也不会因为忘了改而让消息落不进流（JetStream 里没有流覆盖的
// 主题，Publish 直接报 "no responders"）。
var streamSubjects = []string{
	"notification.>",
	"operation.>",
	"cron.>",
	"order.>",
	"service.>",
	"invoice.>",
	"account.>",
	// status.> 是状态页的探活主题（biz/handler/statuspage/defaults.go）。
	// 不在流里的话 js.Publish 直接报错（JetStream 对没有流覆盖的主题不接收），
	// 于是状态页把一个完全健康的 NATS 永远显示成"重大故障"。
	"status.>",
	dlqPrefix + ">",
}

// NatsConfig NATS 配置
type NatsConfig struct {
	URL           string        // NATS 服务器地址
	Name          string        // 客户端名称
	ReconnectWait time.Duration // 重连等待时间
	MaxReconnects int           // 最大重连次数
	// Replicas JetStream 流的副本数（1 = 单节点，无冗余）。
	//
	// 必须可配：写死 1 的话，即便部署了 3 节点 NATS 集群，流依然只存一份 ——
	// 承载它的那个节点挂掉，未消费的 order.paid / invoice.* 全部不可用，
	// 而且集群看起来是健康的，没有任何症状指向"流没有副本"。
	// 反过来，单节点上设 >1 会让 AddStream 直接失败，所以默认必须是 1，
	// 由部署方按实际集群规模显式调大。
	Replicas int
}

// DefaultNatsConfig 默认配置
func DefaultNatsConfig() *NatsConfig {
	return &NatsConfig{
		URL:           nats.DefaultURL,
		Name:          "backend-template",
		ReconnectWait: 2 * time.Second,
		MaxReconnects: 60,
		Replicas:      1,
	}
}

type natsMQ struct {
	conn *nats.Conn
	js   nats.JetStreamContext
	// closed 在连接彻底关闭时被 nats 的 ClosedHandler 关掉，供 Close 等待 Drain 完成。
	closed chan struct{}
	// drained 标记"这次关闭是我们主动发起的"。ClosedHandler 分不清
	// 主动关停与重连耗尽，靠这个标志把正常关停排除在告警之外。
	drained *atomic.Bool
}

type natsSub struct {
	sub *nats.Subscription
}

func (s *natsSub) Unsubscribe() error {
	return s.sub.Unsubscribe()
}

// Drain 停止接收新消息，等本地已投递的消息被 handler 处理完再断开，
// 并保留 durable consumer（Unsubscribe 会把它删掉）。
func (s *natsSub) Drain() error {
	return s.sub.Drain()
}

// NewNats 创建 NATS 消息队列实例（JetStream）。
func NewNats(cfg *NatsConfig) (MessageQueue, error) {
	if cfg == nil {
		cfg = DefaultNatsConfig()
	}

	closed := make(chan struct{})
	drained := &atomic.Bool{}
	var closeOnce sync.Once
	nc, err := nats.Connect(cfg.URL,
		nats.Name(cfg.Name),
		nats.ReconnectWait(cfg.ReconnectWait),
		nats.MaxReconnects(cfg.MaxReconnects),
		// Drain 是异步的：它先停收新消息、把在途消息处理完，最后才真正关闭连接。
		// Close 必须等到这一刻，否则"优雅关闭"只是把 Drain 踢了一脚就退出进程。
		nats.ClosedHandler(func(nc *nats.Conn) {
			// ClosedHandler 有两种触发方式，必须区分：
			//   1. 我们自己调 Drain/Close —— 正常关停，不该告警；
			//   2. MaxReconnects（默认 60 次 × 2s ≈ 2 分钟）耗尽 —— 连接**永久**放弃，
			//      nats.go 不会再自己重连。此后所有 Publish 都失败、所有订阅都收不到
			//      消息，而进程本身活得好好的：健康检查绿的、HTTP 照常返回 200，
			//      只有开通、出账、通知这些异步链路整条静默停摆。
			// 第 2 种一定要吵：它是"服务看起来正常但实际半死"的典型形态。
			if !drained.Load() {
				hlog.Errorf("[MQ] NATS 连接已彻底关闭且不会再重连（重连次数已耗尽），"+
					"发布与订阅全部失效，需人工介入: last_err=%v", nc.LastError())
				alert.Moneyf(context.Background(), alert.ScenarioMQConnectionLost,
					"NATS 连接彻底断开（重连耗尽），异步链路（开通/出账/通知）已停摆: %v", nc.LastError())
			}
			closeOnce.Do(func() { close(closed) })
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("nats connect: %w", err)
	}

	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("nats jetstream: %w", err)
	}
	replicas := cfg.Replicas
	if replicas <= 0 {
		replicas = 1
	}
	if err := ensureStream(js, replicas); err != nil {
		nc.Close()
		return nil, err
	}

	return &natsMQ{conn: nc, js: js, closed: closed, drained: drained}, nil
}

// ensureStream 幂等地创建/更新 SMART 流。
//
// StreamInfo 的错误必须**区分** ErrStreamNotFound 与其它错误：
// 原来是"只要 StreamInfo 报错就 AddStream"，于是权限不足、请求超时、
// JetStream 未启用这些完全不同的故障，全都变成一次注定失败的 AddStream，
// 最终报出来的是"add stream 失败"——真正的原因（比如"这个账号没有 JS 权限"）
// 被盖掉了，排查方向直接跑偏。
func ensureStream(js nats.JetStreamContext, replicas int) error {
	cfg := &nats.StreamConfig{
		Name:      streamName,
		Subjects:  streamSubjects,
		Storage:   nats.FileStorage,
		Retention: nats.LimitsPolicy,
		MaxAge:    7 * 24 * time.Hour,
		Discard:   nats.DiscardOld,
		Replicas:  replicas,
	}
	_, err := js.StreamInfo(streamName)
	switch {
	case err == nil:
		// 已存在：把主题集合对齐（新增主题时生效），失败不致命，仅告警。
		//
		// Replicas 也在 cfg 里，但改副本数需要集群支持；单节点上把它从 1 改成 3
		// 会让 UpdateStream 报错 —— 这里同样只告警，不阻断启动。
		if _, uerr := js.UpdateStream(cfg); uerr != nil {
			hlog.Warnf("nats: update stream %s failed (继续使用现有配置): %v", streamName, uerr)
		}
		return nil
	case errors.Is(err, nats.ErrStreamNotFound):
		if _, cerr := js.AddStream(cfg); cerr != nil {
			// 并发启动时另一个实例可能刚建好，再确认一次再判失败。
			if _, ierr := js.StreamInfo(streamName); ierr == nil {
				return nil
			}
			return fmt.Errorf("nats: add stream %s: %w", streamName, cerr)
		}
		return nil
	default:
		return fmt.Errorf("nats: stream info %s: %w", streamName, err)
	}
}

func (n *natsMQ) Publish(ctx context.Context, subject string, data []byte) error {
	// js.Publish 同步等服务端 ack：落盘成功才返回 nil。
	if _, err := n.js.Publish(subject, data, nats.Context(ctx)); err != nil {
		return fmt.Errorf("nats publish %s: %w", subject, err)
	}
	return nil
}

func (n *natsMQ) Subscribe(subject string, handler Handler) (Subscription, error) {
	return n.bindSubscribe(subject, "", handler, nil)
}

func (n *natsMQ) QueueSubscribe(subject string, queue string, handler Handler) (Subscription, error) {
	return n.bindSubscribe(subject, queue, handler, nil)
}

// bindSubscribe 先幂等地建好 durable consumer，再以 Bind 的方式挂上去。
//
// 为什么不直接 js.Subscribe(nats.Durable(...))：那条路径下**客户端拥有 consumer**。
// nats.go 在订阅时若发现同名 consumer 的配置与本次给的 SubOpt 不一致会报
// ErrConsumerConfigRequired/冲突而订阅失败；更要命的是 Unsubscribe 会把 durable
// consumer 连同它的消费位点一起**删除** —— 一次优雅关闭（或一次连接抖动后的
// 重订阅）就能让 order.paid 的消费位点归零，重启后按 DeliverAll 从头重放全部
// 7 天内的订单支付事件，每一条都会再走一遍开通/记佣。
//
// 现在：consumer 由 AddConsumer 显式建立（已存在则原样复用，不改配置），
// 库只用 nats.Bind(stream, durable) 挂上去消费。Bind 出来的订阅
// Unsubscribe/Drain 都不会删 consumer，位点始终留在服务端。
//
// consumerOpts 可注入（extra）：测试要把 AckWait 从 30s 缩短到秒级才能在
// 合理时间内验证重投与死信，见 nats_test.go。
func (n *natsMQ) bindSubscribe(subject, queue string, handler Handler, extra *consumerTuning) (Subscription, error) {
	durable := durableName(subject, queue)
	cfg := &nats.ConsumerConfig{
		Durable:       durable,
		FilterSubject: subject,
		AckPolicy:     nats.AckExplicitPolicy,
		DeliverPolicy: nats.DeliverAllPolicy,
		AckWait:       ackWait,
		MaxDeliver:    maxDeliver,
	}
	// 两条路径都建 **push** consumer（DeliverSubject 必填）。
	//
	// 非队列那条以前不设 DeliverSubject，建出来的是 pull consumer，
	// 而下面 js.Subscribe(nats.Bind(...)) 要的是 push —— 绑定当场报
	// "consumer is not push based"，Subscribe() 从来就没成功过一次
	// （生产里所有订阅都走 QueueSubscribe，才一直没人发现）。
	// 与队列路径同实现，只是不设 DeliverGroup：单个订阅者独占这条 consumer。
	cfg.DeliverSubject = nats.NewInbox()
	if queue != "" {
		// push + queue group：同一队列组内只有一个实例收到消息。
		cfg.DeliverGroup = queue
	}
	if extra != nil {
		if extra.AckWait > 0 {
			cfg.AckWait = extra.AckWait
		}
		if extra.MaxDeliver > 0 {
			cfg.MaxDeliver = extra.MaxDeliver
		}
	}
	if err := ensureConsumer(n.js, cfg); err != nil {
		return nil, err
	}

	opts := []nats.SubOpt{nats.Bind(streamName, durable), nats.ManualAck()}
	var (
		sub *nats.Subscription
		err error
	)
	if queue != "" {
		sub, err = n.js.QueueSubscribe(subject, queue, n.wrapWith(handler, cfg.MaxDeliver), opts...)
	} else {
		sub, err = n.js.Subscribe(subject, n.wrapWith(handler, cfg.MaxDeliver), opts...)
	}
	if err != nil {
		return nil, fmt.Errorf("nats bind subscribe %s (queue=%q, durable=%s): %w", subject, queue, durable, err)
	}
	return &natsSub{sub: sub}, nil
}

// consumerTuning 覆盖若干 consumer 参数（仅测试用；生产走常量）。
type consumerTuning struct {
	AckWait    time.Duration
	MaxDeliver int
}

// ensureConsumer 幂等地建 durable consumer：已存在就原样复用。
//
// **不 UpdateConsumer**：改 AckWait/MaxDeliver 这类字段服务端允许，但改
// DeliverSubject/DeliverGroup 会直接报错，而多实例部署时每个实例算出的
// DeliverSubject（NewInbox）都不一样 —— 谁最后启动谁就把别人的投递地址覆盖掉。
// 配置真要变，由运维显式删了重建，代码不擅自改动一个正在承载位点的 consumer。
func ensureConsumer(js nats.JetStreamContext, cfg *nats.ConsumerConfig) error {
	if _, err := js.ConsumerInfo(streamName, cfg.Durable); err == nil {
		return nil
	}
	if _, err := js.AddConsumer(streamName, cfg); err != nil {
		// 并发启动时另一个实例可能刚建好，这里再确认一次再判失败。
		if _, ierr := js.ConsumerInfo(streamName, cfg.Durable); ierr == nil {
			return nil
		}
		return fmt.Errorf("nats: add consumer %s on %s: %w", cfg.Durable, streamName, err)
	}
	return nil
}

// wrapWith 把业务 Handler 包成 nats 回调，负责 Ack/Nak 与死信投递。
// maxDeliveries 取自实际生效的 consumer 配置（测试可调小），
// 写死常量的话调小了 MaxDeliver 的 consumer 会在服务端已经放弃投递之后
// 才轮到这里判"该进死信了"，死信永远写不出去。
func (n *natsMQ) wrapWith(handler Handler, maxDeliveries int) nats.MsgHandler {
	if maxDeliveries <= 0 {
		maxDeliveries = maxDeliver
	}
	return func(msg *nats.Msg) {
		err := handler(&Message{Subject: msg.Subject, Data: msg.Data})
		if err == nil {
			if aerr := msg.Ack(); aerr != nil {
				hlog.Errorf("nats: ack %s failed: %v", msg.Subject, aerr)
			}
			return
		}

		// 还能重投就 Nak，让 JetStream 按 AckWait 重发。
		delivered := deliveryCount(msg)
		if delivered < uint64(maxDeliveries) {
			hlog.Warnf("nats: handler %s failed (第 %d/%d 次投递), 将重投: %v",
				msg.Subject, delivered, maxDeliveries, err)
			if nerr := msg.Nak(); nerr != nil {
				hlog.Errorf("nats: nak %s failed: %v", msg.Subject, nerr)
			}
			return
		}

		// 投够次数仍失败：进死信主题并 Ack 掉原消息，避免它无限占着消费位。
		// 死信在流里保留（MaxAge 7 天），运营可以捞出来看/重放。
		hlog.Errorf("nats: handler %s failed %d 次，投入死信 %s%s: %v",
			msg.Subject, delivered, dlqPrefix, msg.Subject, err)
		if _, perr := n.js.Publish(dlqPrefix+msg.Subject, msg.Data); perr != nil {
			hlog.Errorf("nats: publish dlq for %s failed: %v", msg.Subject, perr)
			// 死信也写不进去就别 Ack，留给下一轮（或人工）
			return
		}
		if aerr := msg.Ack(); aerr != nil {
			hlog.Errorf("nats: ack (after dlq) %s failed: %v", msg.Subject, aerr)
		}
	}
}

// deliveryCount 取本条消息已投递次数；元数据取不到时保守按 1 计（当作还能重投）。
func deliveryCount(msg *nats.Msg) uint64 {
	meta, err := msg.Metadata()
	if err != nil || meta == nil {
		return 1
	}
	return meta.NumDelivered
}

// durableName 由主题 + 队列组推导出 durable 名。
// JetStream 的 durable 名不允许出现 `.` `*` `>` 与空格。
func durableName(subject, queue string) string {
	name := subject
	if queue != "" {
		name = queue + "-" + subject
	}
	r := strings.NewReplacer(".", "_", "*", "any", ">", "all", " ", "_")
	return r.Replace(name)
}

// drainTimeout Close 等待 Drain 完成的上限。
//
// 超时就硬关：进程退出不能被一个卡住的 handler 无限拖住
// （JetStream 是 at-least-once，没处理完的消息重启后会重投，不会丢）。
const drainTimeout = 15 * time.Second

// Close 先 Drain 再关闭，并**等到真的关完**。
//
// 直接 conn.Close() 的代价：所有已投递到本地、handler 正在处理的消息连同
// 它们的 Ack 一起被掐断。JetStream 会在 AckWait 之后重投，业务侧看到的是
// 每次滚动发布都伴随一批重复投递 —— 幂等没做到位的 handler（记佣、发通知）
// 就会重复执行。Drain 让在途消息跑完再断。
//
// Drain 本身是**异步**的（它只是标记状态，随后在后台完成并触发 ClosedHandler），
// 所以必须在这里等 closed 信号，否则 Close 返回时进程随即退出，等于没 Drain。
func (n *natsMQ) Close() error {
	if n.conn == nil {
		return nil
	}
	// 先立旗再 Drain：ClosedHandler 靠它区分"主动关停"与"重连耗尽"，
	// 立晚了会在正常关停时误报一条 NATS 断连告警。
	n.drained.Store(true)
	if err := n.conn.Drain(); err != nil {
		// Drain 失败（连接已断等）时退回直接关闭，保证资源一定释放
		hlog.Warnf("nats: drain failed, 直接关闭连接: %v", err)
		n.conn.Close()
		return nil
	}
	select {
	case <-n.closed:
	case <-time.After(drainTimeout):
		hlog.Warnf("nats: drain 超过 %v 未完成，强制关闭连接", drainTimeout)
		n.conn.Close()
	}
	return nil
}
