// 流量配额管控：实例流量超出配额时按配置执行 告警 / 限速 / 停机 三选一
// （HostBill 同款模型，是 PVE 转售的主要盈利保护手段）。
//
// 配置在实例 specs（下单规格带入，运营也可在管理端改）：
//
//	traffic_quota_gb      本周期流量配额（GB），缺省/0 = 不管控
//	traffic_over_action   超额动作: alert(默认) / limit / suspend
//	traffic_limit_mbps    action=limit 时的限速值（Mbps，默认 10）
//
// 数据源：metrics_collect 采集进 instance_metrics 的 traffic_used_gb
// （provisioner 上报的"本周期已用"）。只认 trafficSampleMaxAge 以内的采样：采集断了
// 就不拿几小时前的旧数判断。每实例每自然月只处理一次
// （extra.traffic_over_month 标记）；月初新周期清标记，suspend/limit 的
// 恢复动作由 trafficQuotaReset 自动执行。
//
// 魔方云实例本地最多只提醒（#113）：魔方云开通时就把流量额度（规格 flow）
// 传给了上游，它自己按额度管超额；本地再停机 / 限速是两套管控打架。实例策略配的是 limit / suspend
// 也一律按 alert 做，通知和标记照实写「已发送提醒」。别的渠道照策略执行。
package billing_engine

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// trafficSampleMaxAge 超额检查只认这么久以内的采样。采集（metrics_collect）每小时第 10 分跑一次，
// 检查在第 15 分：留两轮余量，连着两轮没采到（上游出错、接入点停用、列表没翻到）就不拿旧数判断。
const trafficSampleMaxAge = 3 * time.Hour

// alertOnlyChannels 本地超额最多只提醒的渠道（插件名 → 名称）：上游自己按额度管超额。
var alertOnlyChannels = map[string]string{"mofang": "魔方云"}

// alertOnlyChannel 实例的渠道本地是否最多只提醒；是的话返回渠道名称，否则空串。
func alertOnlyChannel(ctx context.Context, si *entity.ServiceInstance) string {
	name, _, ok := service_instance_service.ChannelOf(ctx, si)
	if !ok {
		return ""
	}
	return alertOnlyChannels[name]
}

// runTrafficQuotaCheck 每小时任务：先处理月初恢复，再扫超额。
func runTrafficQuotaCheck(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	month := now.Format("2006-01")
	trafficQuotaReset(ctx, month)

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.tenant_id, si.name,
		       COALESCE(si.specs->>'traffic_quota_gb', ''),
		       COALESCE(si.specs->>'traffic_over_action', 'alert'),
		       COALESCE(si.specs->>'traffic_limit_mbps', '10'),
		       m.traffic_used_gb, m.collected_at
		FROM service_instances si
		JOIN LATERAL (
			SELECT traffic_used_gb, collected_at FROM instance_metrics
			WHERE service_instance_id = si.id
			ORDER BY collected_at DESC LIMIT 1
		) m ON true
		WHERE si.deleted_at IS NULL AND si.status = 1
		  AND COALESCE(si.specs->>'traffic_quota_gb', '') NOT IN ('', '0')
		  AND COALESCE(si.extra->>'traffic_over_month', '') <> $1`, month)
	if err != nil {
		hlog.CtxErrorf(ctx, "traffic_quota: query failed: %v", err)
		return
	}
	type row struct {
		id, tenantID                         int64
		name, quotaStr, action, limitMbpsStr string
		usedGB                               float64
		collectedAt                          time.Time
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.tenantID, &r.name, &r.quotaStr, &r.action, &r.limitMbpsStr, &r.usedGB, &r.collectedAt); err == nil {
			list = append(list, r)
		}
	}
	rows.Close()

	var stale []int64
	for _, r := range list {
		quota := parseFloatSafe(r.quotaStr)
		if quota <= 0 || r.usedGB < quota {
			continue
		}
		if now.Sub(r.collectedAt) > trafficSampleMaxAge {
			stale = append(stale, r.id) // 最近一次采样太旧：采集断了，不拿旧数停机 / 限速 / 发提醒
			continue
		}
		handleTrafficOver(ctx, r.id, r.tenantID, r.name, r.action, r.limitMbpsStr, r.usedGB, quota, month)
	}
	if len(stale) > 0 {
		head := stale
		if len(head) > 10 {
			head = head[:10]
		}
		hlog.CtxWarnf(ctx, "traffic_quota: %d 台按最近一次采样已超额，但采样超过 %s 没更新（采集断了？），这轮不处理：si=%v",
			len(stale), trafficSampleMaxAge, head)
	}
}

// handleTrafficOver 执行超额动作并落标记 + 通知客户。魔方云实例不管策略是什么都只提醒（见文件头）。
func handleTrafficOver(ctx context.Context, siID, tenantID int64, name, action, limitMbps string, used, quota float64, month string) {
	actionDone := "alert"
	var si *entity.ServiceInstance
	if action == "suspend" || action == "limit" {
		si = findInstanceByID(ctx, siID)
		if ch := alertOnlyChannel(ctx, si); ch != "" {
			hlog.CtxInfof(ctx, "traffic_quota: si=%d %s实例本地只提醒（实例策略 %s 不执行，超额由%s按开通时的流量额度自己管）", siID, ch, action, ch)
			action = "alert"
		}
	}
	switch action {
	case "suspend":
		// 本地暂停 + 远端停机（复用欠费停机路径；billing_status 留 normal，
		// 与欠费停机区分，月初 reset 自动恢复）
		// 给客户看的暂停原因（#100，extra.suspension）和状态同一句写，月初恢复时清
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances
			SET status = 2, suspended_at = NOW(),
			    extra = jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text], $3::jsonb),
			    updated_at = NOW()
			WHERE id = $1 AND status = 1`, siID, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeTraffic, "")); err == nil {
			service_instance_service.SyncRemoteByID(ctx, siID, service_instance_service.SyncRequest{
				Verb: service_instance_service.VerbSuspend, Trigger: service_instance_service.TriggerTrafficOver, Reason: "traffic_over"})
			actionDone = "suspend"
		}
	case "limit":
		// 远端限速：经 ChangePlan 下发 net_rate_mbps（proxmox 设网卡 rate；
		// httpdriver 原样转发；不支持的渠道会记 ERROR，动作降级为告警）。
		// 一次性动作、不落任务重试：限速要是排队后才生效，客户收到的是「已发送提醒」、标记也是 alert，
		// 月初就不会去解除，机器会被一直限着。渠道用不了、或渠道变配不认限速（魔方云，#113 起报「不支持」）时
		// Dispatch 返回错误，如实降级成提醒（以前返回 nil，客户收到「已限速」而上游并没有限）。
		if si != nil {
			if err := service_instance_service.DispatchProvisioner(ctx, si,
				service_instance_service.VerbChangePlan, "traffic_over",
				map[string]any{"net_rate_mbps": limitMbps}); err == nil {
				actionDone = "limit"
			}
		}
	}

	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET extra = COALESCE(extra, '{}'::jsonb) ||
		            jsonb_build_object('traffic_over_month', $2::text,
		                               'traffic_over_action_done', $3::text),
		    updated_at = NOW()
		WHERE id = $1`, siID, month, actionDone); err != nil {
		hlog.CtxErrorf(ctx, "traffic_quota: mark si=%d failed: %v", siID, err)
	}

	actText := map[string]string{"alert": "已发送提醒", "limit": "已限速", "suspend": "已暂停服务"}[actionDone]
	notify_service.Dispatch(ctx, &notify_service.Notice{
		TenantID: tenantID,
		Event:    "service.traffic_over",
		Subject:  "流量超出配额提醒",
		Content: fmt.Sprintf("您的实例「%s」本周期流量已用 %.1f GB，超出配额 %.0f GB，%s。"+
			"如需继续使用请联系客服调整配额。", name, used, quota, actText),
		Vars: map[string]string{
			"name": name, "used": fmt.Sprintf("%.1f", used),
			"quota": fmt.Sprintf("%.0f", quota), "action": actText,
		},
		SkipNoRcp: true,
	})
	hlog.CtxWarnf(ctx, "traffic_quota: si=%d over quota (%.1f/%.0f GB), action=%s", siID, used, quota, actionDone)
}

// trafficQuotaReset 月初恢复：上月因流量被停/限的实例，新周期自动复原。
func trafficQuotaReset(ctx context.Context, month string) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, COALESCE(extra->>'traffic_over_action_done', '')
		FROM service_instances
		WHERE deleted_at IS NULL
		  AND COALESCE(extra->>'traffic_over_month', '') NOT IN ('', $1)`, month)
	if err != nil {
		return
	}
	type row struct {
		id     int64
		action string
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.action); err == nil {
			list = append(list, r)
		}
	}
	rows.Close()

	for _, r := range list {
		switch r.action {
		case "suspend":
			// 只恢复"因流量停机"的（billing_status 仍 normal）；欠费停机不动
			if tag, err := globals.DB.Pool.Exec(ctx, `
				UPDATE service_instances
				SET status = 1, suspended_at = NULL, extra = COALESCE(extra, '{}'::jsonb) - $2::text, updated_at = NOW()
				WHERE id = $1 AND status = 2 AND billing_status = 'normal'`, r.id, suspendreason.ExtraKey); err == nil && tag.RowsAffected() > 0 {
				service_instance_service.SyncRemoteByID(ctx, r.id, service_instance_service.SyncRequest{
					Verb: service_instance_service.VerbUnsuspend, Trigger: service_instance_service.TriggerTrafficReset})
			}
		case "limit":
			if si := findInstanceByID(ctx, r.id); si != nil {
				if ch := alertOnlyChannel(ctx, si); ch != "" {
					// 旧版本留下的标记：魔方云变配不认限速，当时回的「成功」是假的，上游从没限过，不用解除
					// （现在魔方云变配收到限速会报不支持，发了只会落一条转人工的失败任务）
					hlog.CtxInfof(ctx, "traffic_quota: si=%d %s实例上月记的限速没有真下发过，只清标记、不发解除限速", r.id, ch)
					break
				}
				// 解除限速：net_rate_mbps=0 表示不限。要落任务重试——限速是真下发过的，解除不了客户就一直被限
				service_instance_service.SyncRemote(ctx, si, service_instance_service.SyncRequest{
					Verb: service_instance_service.VerbChangePlan, Trigger: service_instance_service.TriggerTrafficReset,
					Reason: "traffic_reset", Specs: map[string]any{"net_rate_mbps": "0"}})
			}
		}
		_, _ = globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances
			SET extra = COALESCE(extra, '{}'::jsonb) - 'traffic_over_month' - 'traffic_over_action_done',
			    updated_at = NOW()
			WHERE id = $1`, r.id)
		hlog.CtxInfof(ctx, "traffic_quota: si=%d reset for new month (%s)", r.id, r.action)
	}
}

func parseFloatSafe(s string) float64 {
	var f float64
	_, _ = fmt.Sscanf(s, "%f", &f)
	return f
}

// findInstanceByID 取实例实体（DispatchProvisioner 需要完整实体解析开通渠道）。
func findInstanceByID(ctx context.Context, id int64) *entity.ServiceInstance {
	return repo.NewServiceInstanceRepo().FindByID(ctx, id)
}
