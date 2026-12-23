package service_instance_service

// 过户以后到上游改归属（#124 exec-19）。
//
// 有的渠道把机器开在客户自己的上游用户名下（plugin.OwnerChanger，例如 PVE Cloud 的「按客户归属开通」），
// 客户能从本站一键登录到上游面板里操作机器。所以过户时上游的归属也要一起改，
// 不然新主人打不开上游面板。
//
// 现在本站先改、上游随后改：
//   - 本站改主人的同一个事务里落一条改归属任务（verb=transfer），提交后马上执行；进程这时死掉也有执行器接着做；
//   - 上游是异步的（关机、换网络、可能换内网 IP、再开机）：没做完时任务停在「轮询中」，30 秒看一次，和开通同一套；
//     没发出去、查不到按开通任务的退避重试，用尽或上游自己改失败了转待人工，都告警；
//   - 目标永远是实例现在的租户：连着转了几手，旧任务作废、最后只改到最后的主人名下；
//   - 没改完之前（含待人工、管理员还没关闭的）关掉「打开上游面板」：旧主人名下的每一台都不行——面板是按客户登录的，
//     从自己别的机器进去一样看得到这一台；这台机器也不行，新主人在上游还没有它；
//   - 上游正在改的时候，这台机器别的上游动作排在后面（noOtherRunningSQL、planSync）：不然刚停下的机器又被开起来。

import (
	"context"
	"errors"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// VerbTransfer 过户以后到上游改归属。不走 SyncRemote / DispatchProvisioner，见 runOwnerChangeTask。
const VerbTransfer = entity.TaskVerbTransfer

// panelWaitHint 改完之前「打开上游面板」置灰的原因。
const panelWaitHint = "有实例过户还在同步到上游，完成后才能打开面板"

// transferringSQL 认领、当场同步用：这台机器在上游正在改归属（o 是 provision_tasks 的别名）。
const transferringSQL = `(o.verb = 'transfer' AND o.status = 'polling')`

// OwnerChangePlan 过户前先看好这台机器要不要到上游改归属（要读主机行和接入点配置，放在过户事务外面做）。
type OwnerChangePlan struct {
	Needed      bool
	provisioner string
}

// PlanOwnerChange 这台机器过户以后要不要到上游改归属。
func PlanOwnerChange(ctx context.Context, siID int64) OwnerChangePlan {
	if globals.DB == nil || globals.DB.Pool == nil {
		return OwnerChangePlan{}
	}
	si := loadInstanceAnyState(ctx, siID)
	if si == nil {
		return OwnerChangePlan{}
	}
	name, _, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return OwnerChangePlan{} // 没有上游机器
	}
	base, ok := plugin.Get(name)
	if !ok {
		return OwnerChangePlan{}
	}
	if _, can := base.(plugin.OwnerChanger); !can {
		return OwnerChangePlan{}
	}
	// 接入点配置读不出来的当成要改：任务执行时会因为渠道用不了而失败、告警，不会悄悄漏掉
	inst, err := configuredPlugin(ctx, base, name, endpointID)
	if err != nil {
		hlog.CtxWarnf(ctx, "owner change: 实例 %d 的渠道配置读不出来，按要改归属处理: %v", siID, err)
	} else if oc, can := inst.(plugin.OwnerChanger); !can || !oc.OwnedByCustomer() {
		return OwnerChangePlan{}
	}
	return OwnerChangePlan{Needed: true, provisioner: name}
}

// EnqueueTx 在改主人的事务里落任务，返回任务 id（0 = 不用动上游）。调用方要先锁住实例行；提交后调 KickTask。
// 还没做完的旧任务作废并进来：它们的旧主人这时在上游也可能还拿着这台机器，一起记进 from_tenants。
func (p OwnerChangePlan) EnqueueTx(ctx context.Context, tx pgx.Tx, siID, from, to int64, actor TaskActor) (int64, error) {
	if !p.Needed {
		return 0, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id, t.status, COALESCE(t.request->'from_tenants', '[]'::jsonb)
		  FROM provision_tasks t
		  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.service_instance_id = $1 AND t.verb = 'transfer'
		   AND (t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND r.closed_at IS NULL))
		 ORDER BY t.id
		   FOR UPDATE OF t`, siID)
	if err != nil {
		return 0, err
	}
	var idle []int64
	owners := []int64{from}
	for rows.Next() {
		var (
			id     int64
			status string
			raw    []byte
			prev   []int64
		)
		if err := rows.Scan(&id, &status, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		_ = sonic.Unmarshal(raw, &prev)
		owners = append(owners, prev...)
		if status != entity.TaskStatusRunning {
			idle = append(idle, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	id, err := insertTaskTx(ctx, tx, &entity.ServiceInstance{Id: siID, TenantId: to},
		SyncRequest{Verb: VerbTransfer, Trigger: TriggerTransfer, FromTenants: distinctExcept(owners, to), Provisioner: p.provisioner, Actor: actor}, nil)
	if err != nil {
		return 0, err
	}
	for _, old := range idle {
		if err := cancelTx(ctx, tx, old, "又过户了一次，由新的改归属任务接着做", map[string]any{"superseded_by": id}); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// KickTask 落任务的事务提交后马上执行一次（别的包用；0 = 没落任务，不做事）。
func KickTask(taskID int64) {
	if taskID > 0 {
		kickTask(taskID)
	}
}

func distinctExcept(ids []int64, except int64) []int64 {
	out := []int64{}
	seen := map[int64]bool{except: true}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// runOwnerChangeTask 执行改归属任务：发起，或查上一次发起的进度。poll=true 表示上游还没做完。
// 出错时也返回 result：上游任务号还在不在要记下来，下次才知道是接着查还是重新发起。
func runOwnerChangeTask(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask) (map[string]any, bool, error) {
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return map[string]any{"skipped": true}, false, nil // 上游已经没有这台机器了
	}
	pp, err := globals.ProvisionerForExisting(ctx, name, endpointID)
	if err != nil {
		return nil, false, err
	}
	oc, can := pp.(plugin.OwnerChanger)
	if !can || !oc.OwnedByCustomer() {
		return map[string]any{"skipped": true}, false, nil // 换了渠道，或后来关了「按客户归属开通」：客户进不了上游面板
	}
	prev := anyToMap(t.Result)
	taskID, _ := prev["upstream_task"].(string)
	st, err := oc.ChangeOwner(ctx, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID}, si.TenantId, taskID)
	result := map[string]any{"upstream_task": st.TaskID}
	if err != nil {
		if st.TaskID == "" {
			result["phase"] = "" // 上游没有在办的任务：下次重新发起，轮询的计时也重来
		}
		return result, false, err
	}
	if !st.Done {
		if prev["phase"] != "polling" {
			result["polling_since"] = time.Now().Format(time.RFC3339Nano)
		}
		result["phase"] = "polling"
		return result, true, nil
	}
	result["phase"], result["tenant_id"] = "done", si.TenantId
	// 内网 IP 可能换了：刷新主机信息。刷不到不影响结果，定时同步会补上
	if err := SyncHost(ctx, si); err != nil {
		hlog.CtxWarnf(ctx, "owner change: 实例 %d 改完归属后刷新主机信息没成: %v", si.Id, err)
	}
	return result, false, nil
}

// errOwnerChangeTimeout 上游改归属太久没做完（和开通轮询同一个上限）。按一次失败算，之后照样只查进度。
var errOwnerChangeTimeout = errors.New("上游改归属超过 30 分钟还没做完")

// ownerChangeInFlight 这条改归属已经在上游做着了。
func ownerChangeInFlight(t *entity.ProvisionTask) bool {
	return t.Verb == entity.TaskVerbTransfer && anyToMap(t.Result)["phase"] == "polling"
}

// panelWaiting 现在是不是还不能给 si 的主人打开上游面板：有过户没在上游改完就要等。查不出来也当成要等。
//
// 这个渠道下、这个客户转出去的任何一台没改完都算（面板按客户登录，进去看得到他名下所有机器）；不细分是哪个接入点：
// 两个接入点可能接的是同一套上游。
func panelWaiting(ctx context.Context, si *entity.ServiceInstance) bool {
	provisioner, _, _, _ := resolveProvisioner(ctx, si)
	var waiting bool
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1
		  FROM provision_tasks t
		  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.verb = 'transfer'
		   AND (t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND r.closed_at IS NULL))
		   AND (t.service_instance_id = $1
		        OR (t.request->>'provisioner' = $3 AND t.request->'from_tenants' @> to_jsonb($2::bigint))))`,
		si.Id, si.TenantId, provisioner).Scan(&waiting); err != nil {
		hlog.CtxErrorf(ctx, "owner change: 查实例 %d 有没有没改完的过户: %v", si.Id, err)
		return true
	}
	return waiting
}
