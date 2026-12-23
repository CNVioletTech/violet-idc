package app

import (
	"context"

	"Printf/backend_template/biz/handler/currencycfg"
	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/biz/service/demo_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/cron"
	"Printf/backend_template/pkg/mq"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BillingEvents 持有计费领域事件的订阅句柄与定时任务，用于优雅关闭时退订。
type BillingEvents struct {
	subs      []mq.Subscription
	scheduler *cron.Scheduler
	jobs      []string
}

// ConfigureBillingEvents 装配计费领域的事件订阅与定时任务：
//   - 事件 (architecture.md §6.13)：order.paid → provisioning 开通/续费/变配服务实例
//   - 定时任务 (architecture.md 附录 B)：order_timeout 超时未付订单自动取消
//
// 事件使用 QueueSubscribe 保证多实例部署时每个事件只被一个实例消费。
// MQ 关闭（Noop）时订阅为空操作，order_service 会同步内联开通兜底。
//
// handler 返回 error 的语义（JetStream）：不 Ack，按 AckWait 重投，重投满
// MaxDeliver 次后进死信主题 dlq.order.paid 并打 ERROR —— 所以这里对
// 「可重试的失败」必须 return err，对「格式错误」这类重试也没用的返回 nil。
func ConfigureBillingEvents(runtime *Runtime) *BillingEvents {
	be := &BillingEvents{scheduler: runtime.CronScheduler}

	// order_timeout: 每 10 分钟取消超时未支付订单、关闭超时没付的充值单（6 段 cron 表达式，含秒）。
	// 和后台「补跑」是同一个函数（order_service.RunOrderTimeout）：以前这里只取消订单，充值单只有手动补跑才关。
	if err := runtime.CronScheduler.AddJob("order_timeout", "0 */10 * * * *", func() {
		cancelled, closed := order_service.RunOrderTimeout(context.Background())
		if cancelled > 0 {
			hlog.Infof("order_timeout: cancelled %d expired orders", cancelled)
		}
		if closed > 0 {
			hlog.Infof("order_timeout: closed %d expired pending payments", closed)
		}
	}); err != nil {
		hlog.Errorf("billing jobs: register order_timeout failed: %v", err)
	} else {
		be.jobs = append(be.jobs, "order_timeout")
	}

	// reinstall_reconcile: 每 2 分钟扫一次卡在"重装中"(status=0 + extra.reinstalling_at)
	// 超时的实例并复位，以及对 reinstall_failed 的实例告警。重装本身是同步 HTTP 请求，
	// 进程在窗口内重启/被 OOM 会让实例永久停在 Pending（既不计费也没人能操作）。
	if err := runtime.CronScheduler.AddJob("reinstall_reconcile", "0 */2 * * * *", func() {
		if reset, failed := service_instance_service.ReconcileReinstall(context.Background()); reset > 0 || failed > 0 {
			hlog.Warnf("reinstall_reconcile: reset=%d failed=%d", reset, failed)
		}
	}); err != nil {
		hlog.Errorf("billing jobs: register reinstall_reconcile failed: %v", err)
	} else {
		be.jobs = append(be.jobs, "reinstall_reconcile")
	}

	// provision_task_runner: 每分钟认领到期的开通/生命周期任务（provision_tasks）。
	// 入队时已后台 kick 过一次，这里兜住进程重启丢掉的 goroutine、退避到期的重试与异步开通轮询。
	if err := runtime.CronScheduler.AddJob("provision_task_runner", "0 * * * * *", func() {
		if n := service_instance_service.RunProvisionTasks(context.Background()); n > 0 {
			hlog.Infof("provision_task_runner: processed %d tasks", n)
		}
	}); err != nil {
		hlog.Errorf("billing jobs: register provision_task_runner failed: %v", err)
	} else {
		be.jobs = append(be.jobs, "provision_task_runner")
	}

	// provision_task_requeue: 每 10 分钟看一遍「开通渠道不可用」而转待人工的任务，渠道恢复了就自动重排一次
	// （7 天内、没被关闭的；续费同步除外，见 service_instance_service/provision_task_requeue.go）；
	// 再给转了待人工的「新购补足期数」「过户改归属」发运营提醒（upstream_notice.go）。
	if err := runtime.CronScheduler.AddJob("provision_task_requeue", "30 */10 * * * *", func() {
		if n := service_instance_service.RequeueAndNoticeTasks(context.Background()); n > 0 {
			hlog.Infof("provision_task_requeue: requeued %d tasks", n)
		}
	}); err != nil {
		hlog.Errorf("billing jobs: register provision_task_requeue failed: %v", err)
	} else {
		be.jobs = append(be.jobs, "provision_task_requeue")
	}

	// exchange_rate_sync: 每日 05:15 自动同步汇率（config exchange_rate.auto_daily='1' 才执行；
	// 页面「币种与汇率」上有开关与手动同步按钮，逻辑同一份 currencycfg.SyncRates）
	if err := runtime.CronScheduler.AddJob("exchange_rate_sync", "0 15 5 * * *", func() {
		ctx := context.Background()
		if !currencycfg.AutoSyncEnabled(ctx) {
			return
		}
		if res, err := currencycfg.SyncRates(ctx, 0); err != nil {
			hlog.Errorf("exchange_rate_sync: %v", err)
		} else {
			hlog.Infof("exchange_rate_sync: updated=%v skipped=%d missing=%v", res.Updated, len(res.Skipped), res.Missing)
		}
	}); err != nil {
		hlog.Errorf("billing jobs: register exchange_rate_sync failed: %v", err)
	} else {
		be.jobs = append(be.jobs, "exchange_rate_sync")
	}

	// demo_reset: 每日 04:00 清空演示站的访客数据（只在证书带 demo 特性时真的执行）。
	// 无条件注册、运行时再判：证书是会变的（续期、换版本），注册时判一次会让
	// 「后来才变成演示站」的实例永远不清理。选 04:00 是国内访问低谷。
	if err := runtime.CronScheduler.AddJob("demo_reset", "0 0 4 * * *", func() {
		demo_service.ResetDemoData(context.Background())
	}); err != nil {
		hlog.Errorf("billing jobs: register demo_reset failed: %v", err)
	} else {
		be.jobs = append(be.jobs, "demo_reset")
	}

	// 存量实例主机行回填（extra → service_instance_hosts），幂等，后台跑不阻塞启动
	go func() {
		if n := service_instance_service.BackfillHosts(context.Background()); n > 0 {
			hlog.Infof("host backfill: migrated %d instances", n)
		}
	}()

	// 出账引擎任务组 (architecture.md 附录 B)：出账/自动扣费/到期处理/欠费状态机/提醒
	be.jobs = append(be.jobs, billing_engine.RegisterJobs(runtime.CronScheduler, runtime.Config)...)

	sub, err := runtime.MQ.QueueSubscribe(mq.SubjectOrderPaid, "billing-provisioning", func(msg *mq.Message) error {
		var envelope mq.EventEnvelope
		if err := sonic.Unmarshal(msg.Data, &envelope); err != nil {
			hlog.Errorf("billing events: bad envelope on %s: %v", msg.Subject, err)
			return nil // 格式错误不重试
		}
		var payload mq.OrderEventPayload
		if err := sonic.Unmarshal(envelope.Payload, &payload); err != nil {
			hlog.Errorf("billing events: bad order payload on %s: %v", msg.Subject, err)
			return nil
		}
		if payload.OrderId <= 0 {
			return nil
		}
		if err := service_instance_service.ProvisionFromOrder(context.Background(), payload.OrderId); err != nil {
			hlog.Errorf("billing events: provision order %d failed: %v", payload.OrderId, err)
			return err
		}
		return nil
	})
	if err != nil {
		// 订阅不上 = order.paid 事件没有任何消费者，开通只剩支付路径的内联兜底 +
		// provision_reconcile 对账。必须是 ERROR 级并写明后果，不能只当成一次告警。
		hlog.Errorf("billing events: subscribe %s failed: %v（开通将只依赖内联兜底与对账补偿）",
			mq.SubjectOrderPaid, err)
		return be
	}
	be.subs = append(be.subs, sub)
	hlog.Infof("billing events: subscribed %s (queue=billing-provisioning)", mq.SubjectOrderPaid)
	// 说明：5 类预警事件（到期/低余额/逾期/暂停/账单生成）的通知由
	// billing_engine.publishBillingEvent 同步分发（见该函数注释：同步才能拿到
	// 真实送达结果以驱动去重标记），此处不再重复订阅，避免一条预警发两遍。
	return be
}

// Shutdown 退订全部计费事件并移除定时任务。
func (b *BillingEvents) Shutdown() {
	if b == nil {
		return
	}
	for _, sub := range b.subs {
		if sub == nil {
			continue
		}
		// Drain 而不是 Unsubscribe。
		//
		// JetStream 下 Unsubscribe 会**删掉 durable consumer**，连同它的消费位点：
		// 一次正常的滚动重启就能让 order.paid 的位点归零，新进程按 DeliverAll
		// 从头重放 7 天内的全部订单支付事件 —— 每一条都会再走一遍开通/记佣/
		// 会员累计（renew/upgrade 非幂等，重复即资损）。而且 Unsubscribe 是
		// 立即断开：此刻正在 handler 里跑到一半的开通会连 Ack 都发不出去。
		//
		// Drain 停收新消息、把已投递的处理完再断开，consumer 与位点原样留在
		// 服务端，新进程 Bind 上去从断点继续。失败要说出来：drain 不掉意味着
		// 还有消息在飞，静默吞掉只会让排障从这里断线。
		if err := sub.Drain(); err != nil {
			hlog.Errorf("billing events: drain subscription failed: %v", err)
		}
	}
	b.subs = nil
	if b.scheduler != nil {
		for _, name := range b.jobs {
			b.scheduler.RemoveJob(name)
		}
	}
	b.jobs = nil
}
