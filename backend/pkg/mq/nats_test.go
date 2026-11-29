package mq

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// natsURL 取本地 compose 的 NATS；没有就跳过整组集成测试。
// CI/无 NATS 环境下这些用例不该变红 —— 它们验证的是驱动实现，不是业务逻辑。
func natsURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_NATS_URL")
	if url == "" {
		url = nats.DefaultURL
	}
	host := "127.0.0.1:4222"
	if u := os.Getenv("TEST_NATS_ADDR"); u != "" {
		host = u
	}
	conn, err := net.DialTimeout("tcp", host, 300*time.Millisecond)
	if err != nil {
		t.Skipf("跳过：本地无可用 NATS (%v)", err)
	}
	_ = conn.Close()
	return url
}

func newTestMQ(t *testing.T) *natsMQ {
	t.Helper()
	q, err := NewNats(&NatsConfig{URL: natsURL(t), Name: "mq-test"})
	if err != nil {
		t.Skipf("跳过：NATS JetStream 不可用: %v", err)
	}
	n, ok := q.(*natsMQ)
	if !ok {
		t.Fatalf("NewNats 返回了非 natsMQ 实现: %T", q)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

// uniqueSubject 每个用例一个独立主题，避免用例之间靠 durable 名互相干扰。
func uniqueSubject(prefix string) string {
	return fmt.Sprintf("%s.test_%d", prefix, time.Now().UnixNano())
}

// TestNatsPublishSubscribeAck 验证最基本的往返：js.Publish 拿到 ack、
// 订阅方收到并 Ack，durable consumer 不再重投。
func TestNatsPublishSubscribeAck(t *testing.T) {
	n := newTestMQ(t)
	subject := uniqueSubject("order")

	var got atomic.Int32
	done := make(chan []byte, 1)
	sub, err := n.QueueSubscribe(subject, "test-ack", func(msg *Message) error {
		if got.Add(1) == 1 {
			done <- msg.Data
		}
		return nil
	})
	if err != nil {
		t.Fatalf("QueueSubscribe: %v", err)
	}
	defer func() { _ = sub.Unsubscribe() }()

	if err := n.Publish(context.Background(), subject, []byte("hello")); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	select {
	case data := <-done:
		if string(data) != "hello" {
			t.Fatalf("payload = %q, want %q", data, "hello")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("5s 内没收到消息")
	}

	// Ack 过的消息不该被重投：等一小段时间确认计数没涨。
	time.Sleep(500 * time.Millisecond)
	if c := got.Load(); c != 1 {
		t.Fatalf("消息被投递 %d 次，Ack 后不应重投", c)
	}
}

// TestNatsHandlerErrorRedelivers 验证 handler 返回 error 时消息会被 Nak 重投，
// 而不是像旧实现那样 `_ = handler(...)` 静默丢弃。
func TestNatsHandlerErrorRedelivers(t *testing.T) {
	n := newTestMQ(t)
	subject := uniqueSubject("service")

	var attempts atomic.Int32
	second := make(chan struct{}, 1)
	// 走生产同一条订阅路径（bindSubscribe：AddConsumer + Bind），只把 AckWait
	// 从默认 30s 调到 1s，否则用例要跑成分钟级。此前这里绕开 bindSubscribe
	// 自己拼 nats.Durable(...) 订阅，测的就不是线上真正走的那条路径了。
	sub, err := n.bindSubscribe(subject, "test-retry", func(*Message) error {
		if attempts.Add(1) == 1 {
			return errors.New("boom")
		}
		select {
		case second <- struct{}{}:
		default:
		}
		return nil
	}, &consumerTuning{AckWait: time.Second})
	if err != nil {
		t.Fatalf("QueueSubscribe: %v", err)
	}
	defer func() { _ = sub.Unsubscribe() }()

	if err := n.Publish(context.Background(), subject, []byte("retry-me")); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	select {
	case <-second:
	case <-time.After(10 * time.Second):
		t.Fatalf("10s 内未发生重投，attempts=%d", attempts.Load())
	}
	if c := attempts.Load(); c < 2 {
		t.Fatalf("attempts = %d, 期望至少 2（首投 + 重投）", c)
	}
}

// TestNatsDeadLetter 验证重投到 MaxDeliver 后消息进死信主题 dlq.<原主题>。
func TestNatsDeadLetter(t *testing.T) {
	n := newTestMQ(t)
	subject := uniqueSubject("invoice")

	dlqHit := make(chan []byte, 1)
	dlqSub, err := n.QueueSubscribe(dlqPrefix+subject, "test-dlq", func(msg *Message) error {
		select {
		case dlqHit <- msg.Data:
		default:
		}
		return nil
	})
	if err != nil {
		t.Fatalf("dlq QueueSubscribe: %v", err)
	}
	defer func() { _ = dlqSub.Unsubscribe() }()

	// 同上：走 bindSubscribe，AckWait 缩到 500ms、MaxDeliver 缩到 2，
	// 让"投满次数 → 进死信"在几秒内发生。
	sub, err := n.bindSubscribe(subject, "test-fail", func(*Message) error {
		return errors.New("always fails")
	}, &consumerTuning{AckWait: 500 * time.Millisecond, MaxDeliver: 2})
	if err != nil {
		t.Fatalf("QueueSubscribe: %v", err)
	}
	defer func() { _ = sub.Unsubscribe() }()

	if err := n.Publish(context.Background(), subject, []byte("poison")); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	select {
	case data := <-dlqHit:
		if string(data) != "poison" {
			t.Fatalf("死信 payload = %q, want %q", data, "poison")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("20s 内消息没进死信主题")
	}
}

// TestDurableName 验证 durable 名里不含 JetStream 禁止的字符。
func TestDurableName(t *testing.T) {
	cases := map[string]string{
		"order.paid":          "order_paid",
		"account.low_balance": "account_low_balance",
		"dlq.order.paid":      "dlq_order_paid",
		"notification.>":      "notification_all",
		"service.*":           "service_any",
		"with space":          "with_space",
	}
	for in, want := range cases {
		if got := durableName(in, ""); got != want {
			t.Errorf("durableName(%q) = %q, want %q", in, got, want)
		}
	}
	if got, want := durableName("order.paid", "billing-provisioning"), "billing-provisioning-order_paid"; got != want {
		t.Errorf("durableName with queue = %q, want %q", got, want)
	}
}

// TestNoopUnchanged 明确 Noop 驱动的语义没有随 JetStream 改造变化：
// 全部空操作、永不报错（MQ 关闭时业务路径靠内联兜底）。
func TestNoopUnchanged(t *testing.T) {
	q := NewNoop()
	if err := q.Publish(context.Background(), "order.paid", []byte("x")); err != nil {
		t.Fatalf("noop Publish err = %v", err)
	}
	sub, err := q.Subscribe("order.paid", func(*Message) error { return errors.New("never called") })
	if err != nil || sub == nil {
		t.Fatalf("noop Subscribe = %v, %v", sub, err)
	}
	if err := sub.Unsubscribe(); err != nil {
		t.Fatalf("noop Unsubscribe err = %v", err)
	}
	if err := sub.Drain(); err != nil {
		t.Fatalf("noop Drain err = %v", err)
	}
	qsub, err := q.QueueSubscribe("order.paid", "g", func(*Message) error { return nil })
	if err != nil || qsub == nil {
		t.Fatalf("noop QueueSubscribe = %v, %v", qsub, err)
	}
	if err := q.Close(); err != nil {
		t.Fatalf("noop Close err = %v", err)
	}
}

// TestNatsDrainKeepsConsumer 验证 Drain 之后 durable consumer 仍在
// （Unsubscribe 会把它删掉）—— 这正是优雅关闭改用 Drain 的原因：
// consumer 没了，位点也没了，重启后 DeliverAll 会把流里的消息全部重放一遍。
func TestNatsDrainKeepsConsumer(t *testing.T) {
	n := newTestMQ(t)
	subject := uniqueSubject("order")
	durable := durableName(subject, "test-drain")

	sub, err := n.QueueSubscribe(subject, "test-drain", func(*Message) error { return nil })
	if err != nil {
		t.Fatalf("QueueSubscribe: %v", err)
	}
	if _, err := n.js.ConsumerInfo(streamName, durable); err != nil {
		t.Fatalf("订阅后 consumer %s 应存在: %v", durable, err)
	}
	if err := sub.Drain(); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	// Drain 是异步完成的，给它一点时间真正断开。
	time.Sleep(500 * time.Millisecond)
	if _, err := n.js.ConsumerInfo(streamName, durable); err != nil {
		t.Fatalf("Drain 后 consumer %s 不应被删除: %v", durable, err)
	}
	_ = n.js.DeleteConsumer(streamName, durable)
}

// TestNatsRebindAfterDrain 验证 Drain → 重新订阅可以直接 Bind 上原 consumer，
// 也就是滚动重启后新进程能从断点续消费。
func TestNatsRebindAfterDrain(t *testing.T) {
	n := newTestMQ(t)
	subject := uniqueSubject("service")
	durable := durableName(subject, "test-rebind")

	sub, err := n.QueueSubscribe(subject, "test-rebind", func(*Message) error { return nil })
	if err != nil {
		t.Fatalf("first QueueSubscribe: %v", err)
	}
	if err := sub.Drain(); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	got := make(chan []byte, 1)
	sub2, err := n.QueueSubscribe(subject, "test-rebind", func(msg *Message) error {
		select {
		case got <- msg.Data:
		default:
		}
		return nil
	})
	if err != nil {
		t.Fatalf("re-QueueSubscribe (bind 原 consumer): %v", err)
	}
	defer func() { _ = sub2.Unsubscribe() }()

	if err := n.Publish(context.Background(), subject, []byte("after-drain")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	select {
	case data := <-got:
		if string(data) != "after-drain" {
			t.Fatalf("payload = %q", data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("重新绑定后 5s 内没收到消息")
	}
	_ = n.js.DeleteConsumer(streamName, durable)
}

// TestIsReal 判的是客户端本身而不是配置：Noop 一律 false。
func TestIsReal(t *testing.T) {
	if IsReal(nil) {
		t.Error("IsReal(nil) 应为 false")
	}
	if IsReal(NewNoop()) {
		t.Error("IsReal(Noop) 应为 false")
	}
}

// TestNatsPlainSubscribe 非队列的 Subscribe() 必须真的能收到消息。
//
// 它此前建的是 pull consumer（不设 DeliverSubject），而绑定用的是
// js.Subscribe（push），当场报 "consumer is not push based" —— 也就是说
// Subscribe() 从来没成功过一次。生产里所有订阅都走 QueueSubscribe，
// 这条路径一直没人踩到，直到有人按接口签名调它。
func TestNatsPlainSubscribe(t *testing.T) {
	n := newTestMQ(t)
	subject := uniqueSubject("service")

	done := make(chan []byte, 1)
	sub, err := n.Subscribe(subject, func(msg *Message) error {
		select {
		case done <- msg.Data:
		default:
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer func() { _ = sub.Unsubscribe() }()

	if err := n.Publish(context.Background(), subject, []byte("plain")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	select {
	case data := <-done:
		if string(data) != "plain" {
			t.Fatalf("payload = %q, want %q", data, "plain")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("5s 内没收到消息（非队列 Subscribe 未生效）")
	}
}

// TestNatsStatusProbeSubjectCovered 状态页的探活主题必须被流覆盖。
//
// JetStream 对没有流覆盖的主题直接拒收，而 statuspage 用一次
// Publish("status.probe") 判断 MQ 是否健康 —— 漏了这个主题，
// 一个完全正常的 NATS 会被状态页永远显示成"重大故障"。
func TestNatsStatusProbeSubjectCovered(t *testing.T) {
	n := newTestMQ(t)
	if err := n.Publish(context.Background(), "status.probe", []byte("ping")); err != nil {
		t.Fatalf("status.probe 未被 SMART 流覆盖: %v", err)
	}
}

// TestNatsCloseDrains Close 必须等 Drain 真正完成再返回。
//
// 直接 conn.Close() 会把在途消息连同它们的 Ack 一起掐断，重启后成批重投。
func TestNatsCloseDrains(t *testing.T) {
	q, err := NewNats(&NatsConfig{URL: natsURL(t), Name: "mq-test-close"})
	if err != nil {
		t.Skipf("跳过：NATS JetStream 不可用: %v", err)
	}
	n, ok := q.(*natsMQ)
	if !ok {
		t.Fatalf("NewNats 返回了非 natsMQ 实现: %T", q)
	}
	if err := n.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !n.conn.IsClosed() {
		t.Fatal("Close 返回时连接还没关闭：Drain 是异步的，必须等它完成")
	}
	// 幂等：重复 Close 不该 panic
	if err := n.Close(); err != nil {
		t.Fatalf("重复 Close: %v", err)
	}
}
