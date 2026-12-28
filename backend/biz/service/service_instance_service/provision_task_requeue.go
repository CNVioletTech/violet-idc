package service_instance_service

// 渠道恢复后自动重排「待人工」的任务（主人 Q2）。
//
// 开通渠道（插件 / 接入点）停用一阵子再启用，期间的开通、暂停、解除暂停、退订、变配任务早就重试用尽
// 转了待人工；以前只能管理员在开通任务页一条条点重试。现在定时（每 10 分钟）看一遍：
//
//   - 只管最近一次失败是「开通渠道不可用」、7 天内转待人工、没被管理员关闭、还没被自动重排过的任务；
//   - 渠道现在能用了（只看本地配置：插件启用、接入点存在且启用、插件一致，不连上游）才重排，
//     重排 = 次数清零、放回队列，由执行器每分钟按批取走一条一条做（代码审查 upgrade-11：以前每条起一个协程
//     马上执行，攒了几百条的接入点一恢复就几百个请求同时打上去），之后照原退避走；每条任务最多自动重排一次；
//   - **续费同步不自动重排**：它在上游是「下单 + 付款」，管理员可能已经在上游手工续过了，
//     再自动做一次就多花一期上游的钱——只能管理员在任务页手动重试；
//   - **不幂等、又已经发到过上游的不自动重排**（result.upstream_called，代码审查 upgrade-10；2.6.3.1 E1 + E2）：
//     前几次上游报错或超时，动作其实可能已经生效。不幂等的是两种：还没进入轮询的开通（通用上游是「下单 + 付款」）、
//     变配（转售渠道是「下升配单 + 付款」），再做一遍可能再下一张上游单——留在待人工，由管理员核对后手动重试或关闭
//     （任务页照样标着「已发到上游」）。暂停、解除暂停、退订在上游只是置状态 / 释放，做两遍结果一样；轮询中的开通
//     只查进度不下单——这几种发到过上游也照排（以前一律排除，客户付了钱的机器要等管理员手动重试才解封）；
//   - **升级前就失败过的不幂等任务不自动重排**（2.6.3.1 B1）：那时还不记 upstream_called，前几次发没发到过上游
//     不知道。只有从第 1 次执行起就由新版本经手的（result.upstream_tracked）才按上面的标记判断；
//   - 渠道声明了开通 / 变配能安全重试、这条按这个判断执行过的（result.retry_safe，2.6.3.1 R2h）不受上面两条限制；
//   - 重排过的任务在 result 里记 auto_requeued_at，任务页据此标出「系统自动重排过」。
//
// 暂停 / 解除暂停重排后执行前照样核对本地状态（规则 1），本地已经不想要了会自己作废。

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const requeueWindowDays = 7

var (
	// requeueBatch 一页取多少条候选（按 id 翻页；测试会调小）。
	requeueBatch = 200
	// requeueScanMax 一轮最多看多少条候选（防极端情况下一轮跑太久，剩下的下一轮接着看；测试会调小）。
	requeueScanMax = 5000

	// requeueCursor 上一轮看到哪条候选了：下一轮从它后面接着看，看到底再从头绕回来（复查 S4 遗留）。
	// 以前每轮都从 id 最小的看起，一个长期坏掉的渠道攒下 requeueScanMax 条以上候选时，后面的每轮都看不到。
	// 只记在本进程内存里：重启后从头看起，多副本各看各的，都不影响正确性（重排是条件更新）。
	requeueCursor int64
	requeueMu     sync.Mutex
)

// requeueSafeSQL 自动重排的幂等条件（E1 + E2 + B1 + C7）：不幂等的动作（见 nonIdempotentTaskSQL：变配、
// 不是「轮询中且有机器号」的开通）只在确知没发到过上游时才排——没记 upstream_called，而且这条任务从第 1 次执行起
// 就由会记这个标记的版本经手（upstream_tracked）。升级前就失败过的老任务没有这个标记，发没发过上游不知道，一律留在
// 待人工（B1：以前没标记就当没发过，渠道恢复后照样重排、再下一单）。暂停、解除暂停、退订、轮询中的开通照排。
// 渠道声明了能安全重试、按这个判断执行过的（result.retry_safe，R2h）也照排：重做能认出上一次已经建的。
// 候选查询和条件重排两处共用，t 是 provision_tasks 的别名。
var requeueSafeSQL = `NOT (` + strings.NewReplacer("verb", "t.verb", "result", "t.result").Replace(nonIdempotentTaskSQL) + `
	                  AND COALESCE(t.result->>'retry_safe', '') <> 'true'
	                  AND (COALESCE(t.result->>'upstream_called', '') = 'true' OR COALESCE(t.result->>'upstream_tracked', '') <> 'true'))`

// autoRequeueVerbs 渠道恢复后可以自动重排的动作（续费同步除外）。
var autoRequeueVerbs = []string{
	entity.TaskVerbProvision, entity.TaskVerbSuspend, entity.TaskVerbUnsuspend,
	entity.TaskVerbTerminate, entity.TaskVerbChangePlan, entity.TaskVerbTransfer,
}

// RequeueRecoveredChannelTasks 渠道恢复后自动重排待人工的任务，返回重排条数（cron 调用）。
// 多副本安全：重排是条件更新，同一条只有一个副本能改成。
func RequeueRecoveredChannelTasks(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	// 按 id 翻页看候选。以前只取 id 最小的前 200 条，渠道能不能用是查出来以后才判断的：
	// 一个长期坏掉的接入点攒下 200 条以上待人工任务，别的接入点恢复后它的任务（id 更大）每一轮都
	// 排不进前 200 条，7 天后过了窗口就再也不会被自动重排（复查 S4）。
	// 一轮最多看 requeueScanMax 条，从上一轮停下的地方接着看（requeueCursor），看到底从头绕回到本轮起点：
	// 候选再多，每条也至少每 ⌈候选数 / requeueScanMax⌉ 轮被看到一次（复查 S4 遗留）。
	requeueMu.Lock()
	defer requeueMu.Unlock()
	type cand struct {
		id, siID int64
		verb     string
		polling  bool
	}
	usable := map[string]bool{} // 同一渠道一轮只判断一次
	n, scanned := 0, 0
	start := requeueCursor
	cursor, upper := start, int64(math.MaxInt64) // 这一段看 (cursor, upper]
	for scanned < requeueScanMax {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT t.id, t.verb, t.service_instance_id,
			       COALESCE(t.result->>'phase', '') = 'polling' AND COALESCE(t.result->>'external_id', '') <> ''
			  FROM provision_tasks t
			  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
			 WHERE t.status = 'failed' AND t.attempts >= t.max_attempts
			   AND r.closed_at IS NULL
			   AND t.verb = ANY($1)
			   AND t.last_error LIKE '开通渠道不可用%'
			   AND t.finished_at > NOW() - make_interval(days => $2)
			   AND NOT (COALESCE(t.result, '{}'::jsonb) ? 'auto_requeued_at')
			   AND `+requeueSafeSQL+`
			   AND t.id > $3 AND t.id <= $4
			 ORDER BY t.id
			 LIMIT `+strconv.Itoa(requeueBatch), autoRequeueVerbs, requeueWindowDays, cursor, upper)
		if err != nil {
			hlog.CtxErrorf(ctx, "task requeue: query: %v", err)
			break
		}
		var list []cand
		for rows.Next() {
			var c cand
			if rows.Scan(&c.id, &c.verb, &c.siID, &c.polling) == nil {
				list = append(list, c)
			}
		}
		rows.Close()
		for _, c := range list {
			cursor = c.id
			si := loadInstanceAnyState(ctx, c.siID)
			if si == nil {
				continue
			}
			name, endpointID := taskChannel(ctx, si, c.verb, c.polling)
			if name == "" {
				continue
			}
			// 还没发出去的新开通要看授权（开通类收费插件授权不可用时只挡新开通，Q71）；
			// 轮询中的开通和已开通实例的生命周期动作只看开关，和 pollProvision / DispatchProvisioner 一致
			fresh := c.verb == entity.TaskVerbProvision && !c.polling
			key := name + "#" + strconv.FormatInt(endpointID, 10) + "#" + strconv.FormatBool(fresh)
			ok, seen := usable[key]
			if !seen {
				var err error
				if fresh {
					_, err = globals.ProvisionerForEndpoint(ctx, name, endpointID)
				} else {
					_, err = globals.ProvisionerForExisting(ctx, name, endpointID)
				}
				ok = err == nil
				usable[key] = ok
			}
			if ok && requeueRecovered(ctx, c.id, c.verb, c.siID) {
				n++
			}
		}
		scanned += len(list)
		if len(list) < requeueBatch { // 这一段看完了
			if upper != math.MaxInt64 || start == 0 {
				cursor = 0 // 一圈看完：下一轮从头看
				break
			}
			cursor, upper = 0, start // 从头接着看到本轮的起点
		}
	}
	requeueCursor = cursor
	if n > 0 {
		hlog.CtxInfof(ctx, "task requeue: 渠道已恢复，自动重排 %d 条待人工任务", n)
	}
	return n
}

// taskChannel 任务要走的渠道：还没下单的开通看商品当前配置（与 provisionRemote 一致）；
// 已经在轮询进度的开通、生命周期动作看实例主机行（与 pollProvision / DispatchProvisioner 一致）。
// 没有远端渠道返回空。
func taskChannel(ctx context.Context, si *entity.ServiceInstance, verb string, polling bool) (string, int64) {
	if verb == entity.TaskVerbProvision && !polling {
		ptype, _, endpointID := productProvisioner(ctx, si.ProductId)
		if ptype == "" || ptype == "manual" {
			return "", 0
		}
		return ptype, endpointID
	}
	name, _, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return "", 0
	}
	return name, endpointID
}

// requeueRecovered 条件重排一条待人工任务（放回队列，交给执行器）。开通任务另加一道：同一实例已有开通任务
// 在排队 / 执行 / 轮询时不重排（与任务页手动重试同一规则，免得开出两台）。
func requeueRecovered(ctx context.Context, id int64, verb string, siID int64) bool {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks t
		   SET status = 'queued', attempts = 0, next_run_at = NOW(), last_error = '', finished_at = NULL,
		       result = (`+resetPollingWindowSQL+`) - '`+taskOpsNoticedKey+`' || jsonb_build_object('auto_requeued_at', NOW(),
		                                                            'auto_requeue_reason', '开通渠道已恢复，系统自动重排'),
		       updated_at = NOW()
		 WHERE t.id = $1 AND t.status = 'failed' AND t.attempts >= t.max_attempts
		   AND `+requeueSafeSQL+`
		   AND NOT EXISTS (SELECT 1 FROM provision_task_reviews r WHERE r.task_id = t.id AND r.closed_at IS NOT NULL)
		   AND NOT (t.verb = 'provision' AND EXISTS (
		        SELECT 1 FROM provision_tasks o
		         WHERE o.service_instance_id = t.service_instance_id AND o.verb = 'provision'
		           AND o.id <> t.id AND o.status IN ('queued', 'running', 'polling')))`, id)
	if err != nil {
		hlog.CtxWarnf(ctx, "task requeue %d: %v", id, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		return false
	}
	if verb == entity.TaskVerbProvision {
		setHostProvision(ctx, siID, entity.ProvisionStatusQueued, "")
	}
	hlog.CtxInfof(ctx, "task requeue: 任务 %d（%s，实例 %d）的开通渠道已恢复，自动重排", id, verb, siID)
	return true
}
