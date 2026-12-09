package service_instance_service

// 续费同步上游（2.5.0.5）：管理员手工续费、自动续费也让转售上游续费，并且「先看上游到期日，够了不续」。
//
// 做法照 main（5fcca2fe、ba173734、21279ad6、d8093c63 的平台侧），按 2.5.0.x 现有的 syncRemoteOrRetry / 开通任务最小改写：
//   - 三条续费路径（客户续费单、管理员手工续费、自动续费）都走 SyncRenew → syncRemoteOrRetry：当场试一次，失败落任务按退避重试；
//   - 插件实现了 plugin.RenewerUntil（魔方 V10、老魔方财务、通用上游）时，目标是本地实例此刻的到期时间（执行那一刻重读，
//     重试时也是最新的），插件先读上游到期日，已经够了就不续，不够只续差的；
//   - 插件判断要人处理的（读不到到期日、超上限……，plugin.ErrNeedsManual）不自动重试，直接落一条用尽的任务、告警一次；
//   - 同一台机器的续费同步一次只做一个（数据库会话锁，多副本也算数）：两个续费同时来（管理员连点两次、客户续费单和手工续费
//     撞在一起、当场失败转出的任务和下一次续费撞在一起），后来的那个等前一个做完、重读本地和上游的到期日，只补剩下的差。
//     main 上用「执行中」占位任务做同一件事（21279ad6）；2.5.0.x 没有占位那套，用锁最小；
//   - 当场同步有时间上限（renewInlineTimeout，和执行器的 10 分钟一样，见 main 的 B4 修复）。

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// renewInlineTimeout 当场续费同步（syncRemoteOrRetry）的时间上限，和任务执行器的 taskExecTimeout 一样（测试会改短）。
//
// 和执行器回收的关系：执行器把「执行中」超过 taskExecTimeout + 2 分钟的任务当成进程死掉、放回队列重做。2.5.0.x 的当场同步
// 不落占位任务，不会被回收；任务执行本身受 taskExecTimeout 管，在被回收之前就结束。万一回收重跑和原来那次撞在一起
// （或者和当场同步撞在一起），续费同步锁让后来的那个等前一个做完、重读本地和上游的到期日再判断，不会重复续。
var renewInlineTimeout = taskExecTimeout

// renewLockClass 续费同步会话锁的命名空间（pg_advisory_lock(class, 实例 id) 的第一个键，"RENW"）。
const renewLockClass int32 = 0x52454e57

// SyncRenew 本地续费落库以后把上游那一份也续上（只对实现了续费同步的转售渠道有效，其余渠道直接算做完）。
//
//   - si：续费**之后**的实例（只用来定位；真正的目标在拿到锁以后重读）；
//   - cycle / periods：本地这次续的周期和期数（没实现 RenewerUntil 的老插件按它续）；
//   - prevExpires：本地这次续费**之前**的到期时间（续费上限按它算，见 plugin.RenewLagMonthsMax；零值时按周期往前推）；
//   - orderID：客户续费单的订单号，管理员续费、自动续费给 0。
//
// 失败落任务重试并告警，不回滚本地续费（本地计费优先）。会花上游余额。
func SyncRenew(ctx context.Context, si *entity.ServiceInstance, cycle string, periods int, prevExpires time.Time, orderID int64) {
	if si == nil {
		return
	}
	if periods <= 0 {
		periods = 1
	}
	specs := map[string]any{"periods": periods}
	request := map[string]any{"billing_cycle": cycle, "periods": periods}
	if !prevExpires.IsZero() {
		specs["prev_expires_at"] = prevExpires
		request["prev_expires_at"] = prevExpires.Format(time.RFC3339)
	}
	syncRemoteOrRetry(ctx, si, VerbRenew, entity.TaskVerbRenew, cycle, specs, orderID, request)
}

// SyncRenewByID 同 SyncRenew，按实例 id（计费引擎的自动续费只有 id）。
func SyncRenewByID(ctx context.Context, siID int64, cycle string, periods int, prevExpires time.Time) {
	si := repo.NewServiceInstanceRepo().FindByID(ctx, siID)
	if si == nil {
		return
	}
	SyncRenew(ctx, si, cycle, periods, prevExpires, 0)
}

// dispatchRenewLocked 拿到这台机器的续费同步锁以后重读实例、再续：前一个续费同步可能刚做完，
// 目标（本地到期日）和上游到期日都以此刻为准，只补剩下的差。
func dispatchRenewLocked(ctx context.Context, siID int64, cycle string, specs map[string]any) error {
	return withRenewLock(ctx, siID, func(ctx context.Context) error {
		si := loadInstanceAnyState(ctx, siID)
		if si == nil {
			return nil
		}
		return DispatchProvisioner(ctx, si, VerbRenew, cycle, specs)
	})
}

// withRenewLock 同一台机器的续费同步一次只做一个（会话级 advisory lock，要在同一条连接上解锁）。
// 等锁受 ctx 管：后台任务 10 分钟，当场同步跟着请求走。拿不到锁返回错误——这时还没发到上游，落任务重试是安全的。
func withRenewLock(ctx context.Context, siID int64, fn func(ctx context.Context) error) error {
	if globals.DB == nil || globals.DB.Pool == nil {
		return errors.New("续费同步：数据库没连上")
	}
	conn, err := globals.DB.Pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("续费同步：取数据库连接失败（还没发到上游）: %w", err)
	}
	defer conn.Release()
	key := int32(siID & 0x7fffffff)
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1::int, $2::int)`, renewLockClass, key); err != nil {
		return fmt.Errorf("续费同步：等这台机器上一个续费同步做完时出错（还没发到上游）: %w", err)
	}
	defer func() {
		// 请求的 ctx 可能已经结束，解锁用不受它影响的 ctx；解锁失败就把连接扔掉（会话结束锁自然释放）
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, err := conn.Exec(uctx, `SELECT pg_advisory_unlock($1::int, $2::int)`, renewLockClass, key); err != nil {
			hlog.CtxWarnf(ctx, "renew sync: unlock instance %d: %v", siID, err)
			_ = conn.Conn().Close(uctx)
		}
	}()
	return fn(ctx)
}

// recordManualRenewTask 当场同步时插件判断要人处理（plugin.ErrNeedsManual）：不自动重试，直接落一条用尽的任务，
// 任务页看得到原因、管理员核对上游以后可以手动重试或关闭。
func recordManualRenewTask(ctx context.Context, si *entity.ServiceInstance, taskVerb string, orderID int64, request map[string]any, cause error) (int64, error) {
	reqRaw, _ := sonic.Marshal(request)
	if len(reqRaw) == 0 {
		reqRaw = []byte("{}")
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                             next_run_at, request, last_error, actor_type, actor_id,
		                             started_at, finished_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'failed', $5::int, $5::int, NOW(), $6::jsonb, $7, $8, 0, NOW(), NOW(), NOW(), NOW())
		RETURNING id`,
		si.Id, orderID, si.TenantId, taskVerb, taskDefaultMaxAttempts, string(reqRaw), truncateErr(cause.Error()),
		entity.ActorSystem).Scan(&id)
	return id, err
}

// ==================== 续费同步结果（照 main provisioner_apply.go） ====================

// renewNoteKey 续费同步结果的槽（executeTask 挂，DispatchProvisioner 写，记进任务结果）。
type renewNoteKey struct{}

type renewNote struct{ out *plugin.RenewOutcome }

func withRenewNote(ctx context.Context) (context.Context, *renewNote) {
	n := &renewNote{}
	return context.WithValue(ctx, renewNoteKey{}, n), n
}

// noteRenewOutcome 打日志，并在挂了槽时记下结果。
func noteRenewOutcome(ctx context.Context, siID int64, out *plugin.RenewOutcome) {
	if out == nil {
		return
	}
	switch {
	case out.NoExpiry:
		hlog.CtxInfof(ctx, "renew sync: instance %d 的上游不按到期管，不用续", siID)
	case out.Periods == 0:
		hlog.CtxInfof(ctx, "renew sync: instance %d 的上游到期 %s 已经够了，不用续", siID, out.UpstreamBefore.Format(time.RFC3339))
	default:
		hlog.CtxInfof(ctx, "renew sync: instance %d 上游到期 %s，续了 %d 期，约到 %s", siID,
			out.UpstreamBefore.Format(time.RFC3339), out.Periods, out.UpstreamAfter.Format(time.RFC3339))
	}
	if n, _ := ctx.Value(renewNoteKey{}).(*renewNote); n != nil {
		n.out = out
	}
}

// renewLocalFrom 本地这次续费前的到期时间（续费上限按它算，见 plugin.RenewLagMonthsMax）：
// 调用方记下的 prev（当场同步给 time.Time，任务里存的是 RFC3339 字符串）；没记下（老任务）或者不早于
// 新到期时，按「新到期往前推本地周期 × 期数」补（与本地续费延期同一个周期映射）。
func renewLocalFrom(prev any, until time.Time, cycle string, periods int) time.Time {
	var t time.Time
	switch v := prev.(type) {
	case time.Time:
		t = v
	case string:
		t, _ = time.Parse(time.RFC3339, v)
	}
	if !t.IsZero() && t.Before(until) {
		return t
	}
	return until.Add(-addBillingCycle(until, cycle, int32(periods)).Sub(until))
}

// renewOutcomeResult 续费同步结果写进任务 result 的样子。
func renewOutcomeResult(out *plugin.RenewOutcome) map[string]any {
	if out == nil {
		return nil
	}
	m := map[string]any{"no_expiry": out.NoExpiry, "periods": out.Periods}
	if !out.UpstreamBefore.IsZero() {
		m["upstream_before"] = out.UpstreamBefore.Format(time.RFC3339)
		m["upstream_after"] = out.UpstreamAfter.Format(time.RFC3339)
	}
	return map[string]any{"renew": m}
}
