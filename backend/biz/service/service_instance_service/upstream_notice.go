package service_instance_service

// 上游的事要站长处理的，发运营提醒（后台通知记录、客服邮箱、钉钉 / 企微 / Webhook），不只写日志（#124 exec-17、exec-19）：
//   - 上游先到期：每天的检查（CheckUpstreamExpiringSoon）查到的；
//   - 新购补足上游期数、过户改归属转了待人工：和「渠道恢复后重排任务」一起每 10 分钟看一遍（RequeueAndNoticeTasks）。
//     还会自动重试的不提醒：上游抖一下，一两分钟后自己就好了。
//
// 同一件事处理好之前只提醒一次，同一轮的合成一条：
//   - 上游先到期在实例 extra 记 upstream_first_noticed，不再先到期（续上了、退订了）时清掉，以后再差出来重新提醒；
//   - 待人工任务在 result 记 ops_noticed_at，管理员点了重试、渠道恢复后自动重排时清掉，又失败的再提醒一次。上游没钱时一天能
//     失败很多单，所以同一种一小时最多一条，中间失败的攒到下一条。
//
// 记号都是条件更新，几个副本同时跑也只有一个能记上、只发一条。

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/i18n"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	// upstreamFirstNoticedKey 实例 extra 里「上游先到期已经提醒过」的记号（时间），不给客户看（customerHiddenInstanceExtraKeys）。
	upstreamFirstNoticedKey = "upstream_first_noticed"
	// taskOpsNoticedKey 任务 result 里「转待人工已经提醒过」的记号（时间）。
	taskOpsNoticedKey = "ops_noticed_at"
	// opsNoticeListMax 一条提醒里最多列几台。
	opsNoticeListMax = 20
)

// opsText 运营提醒的文案（locales 的 notice.<key>）。运营提醒没有客户，按默认语言。
func opsText(key string, vars map[string]string) string {
	return i18n.T(i18n.Default, "notice."+key, vars)
}

// sendOpsList 发一条列着几台机器的提醒：标题、正文是 notice.<key>.subject / .content，lines 一台一行。
func sendOpsList(ctx context.Context, event, key string, lines []string, tail ...string) {
	total := len(lines)
	if total > opsNoticeListMax {
		lines = append(lines[:opsNoticeListMax:opsNoticeListMax],
			opsText("upstream_list_rest", map[string]string{"count": strconv.Itoa(total - opsNoticeListMax)}))
	}
	vars := map[string]string{"count": strconv.Itoa(total), "detail": strings.Join(append(lines, tail...), "\n")}
	notify_service.NotifyOps(ctx, event, opsText(key+".subject", vars), opsText(key+".content", vars), vars)
}

// noticeUpstreamExpiring 上游先到期的运营提醒：只列还没提醒过的，提醒过、还没处理好的带一句有几台。
// list 是这一次查到的全部；不在里面的机器清掉记号。
func noticeUpstreamExpiring(ctx context.Context, list []UpstreamExpiringSoon) {
	ids := make([]int64, 0, len(list))
	for _, it := range list {
		ids = append(ids, it.InstanceID)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances SET extra = extra - $2::text
		 WHERE extra ? $2::text AND NOT (id = ANY($1))`, ids, upstreamFirstNoticedKey); err != nil {
		hlog.CtxWarnf(ctx, "upstream expiring: 清提醒记号: %v", err)
	}
	if len(ids) == 0 {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE service_instances SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object($2::text, NOW())
		 WHERE id = ANY($1) AND NOT (COALESCE(extra, '{}'::jsonb) ? $2::text)
		RETURNING id`, ids, upstreamFirstNoticedKey)
	if err != nil {
		hlog.CtxWarnf(ctx, "upstream expiring: 记提醒: %v", err)
		return
	}
	fresh := map[int64]bool{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			fresh[id] = true
		}
	}
	rows.Close()
	if len(fresh) == 0 {
		return
	}
	var lines, tail []string
	for _, it := range list {
		if !fresh[it.InstanceID] {
			continue
		}
		vars := map[string]string{"id": strconv.FormatInt(it.InstanceID, 10), "name": it.Name, "channel": it.Channel, "external_id": it.ExternalID,
			"upstream_expires_at": noticeTime(it.Upstream), "expires_at": noticeTime(it.Local), "stale": ""}
		if it.stale() {
			vars["stale"] = opsText("upstream_expires_first.stale", map[string]string{"read_at": noticeTime(it.ReadAt)})
		}
		lines = append(lines, opsText("upstream_expires_first.line", vars))
	}
	if n := len(list) - len(lines); n > 0 {
		tail = append(tail, opsText("upstream_expires_first.pending", map[string]string{"count": strconv.Itoa(n)}))
	}
	sendOpsList(ctx, notify_service.EventUpstreamExpiresFirst, "upstream_expires_first", lines, tail...)
}

// manualTaskNotices 转待人工以后要发运营提醒的任务。
var manualTaskNotices = []struct{ event, key, cond string }{
	{notify_service.EventUpstreamTermFailed, "upstream_term_failed", `t.verb = 'renew' AND t.request->>'trigger' = '` + TriggerProvisionTerm + `'`},
	{notify_service.EventUpstreamTransferFailed, "upstream_transfer_failed", `t.verb = 'transfer'`},
}

// RequeueAndNoticeTasks 每 10 分钟（后台补跑同一个函数）：先把渠道恢复了的待人工任务重排，剩下要人处理的发运营提醒。
// 返回重排条数。
func RequeueAndNoticeTasks(ctx context.Context) int {
	n := RequeueRecoveredChannelTasks(ctx)
	if globals.DB == nil || globals.DB.Pool == nil {
		return n
	}
	for _, k := range manualTaskNotices {
		noticeManualTasks(ctx, k.event, k.key, k.cond)
	}
	return n
}

func noticeManualTasks(ctx context.Context, event, key, cond string) {
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH due AS (
		    SELECT t.id
		      FROM provision_tasks t
		      JOIN service_instances si ON si.id = t.service_instance_id AND si.deleted_at IS NULL AND si.status <> 4
		     WHERE t.status = 'failed' AND t.attempts >= t.max_attempts AND `+cond+`
		       AND NOT (COALESCE(t.result, '{}'::jsonb) ? $1::text)
		       AND NOT EXISTS (SELECT 1 FROM provision_task_reviews r WHERE r.task_id = t.id AND r.closed_at IS NOT NULL)
		       AND NOT EXISTS (SELECT 1 FROM provision_tasks t
		                        WHERE t.status = 'failed' AND `+cond+` AND (t.result->>$1::text)::timestamptz > NOW() - INTERVAL '1 hour')
		       FOR UPDATE OF t SKIP LOCKED),
		marked AS (
		    UPDATE provision_tasks t SET result = COALESCE(t.result, '{}'::jsonb) || jsonb_build_object($1::text, NOW())
		      FROM due WHERE t.id = due.id
		    RETURNING t.id, t.service_instance_id)
		SELECT m.id, si.id, COALESCE(si.name, ''), COALESCE(NULLIF(e.title, ''), h.provisioner, ''), COALESCE(h.external_id, ''), si.expires_at
		  FROM marked m
		  JOIN service_instances si ON si.id = m.service_instance_id
		  LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		  LEFT JOIN provisioner_endpoints e ON e.id = h.endpoint_id
		 ORDER BY m.id`, taskOpsNoticedKey)
	if err != nil {
		hlog.CtxWarnf(ctx, "ops notice %s: %v", event, err)
		return
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var (
			taskID, siID            int64
			name, channel, external string
			expires                 *time.Time
		)
		if err := rows.Scan(&taskID, &siID, &name, &channel, &external, &expires); err != nil {
			hlog.CtxWarnf(ctx, "ops notice %s: scan: %v", event, err)
			continue
		}
		vars := map[string]string{"task_id": strconv.FormatInt(taskID, 10), "id": strconv.FormatInt(siID, 10), "name": name,
			"channel": channel, "external_id": external, "expires_at": "-"}
		if expires != nil {
			vars["expires_at"] = noticeTime(*expires)
		}
		lines = append(lines, opsText(key+".line", vars))
	}
	if err := rows.Err(); err != nil {
		hlog.CtxWarnf(ctx, "ops notice %s: %v", event, err)
	}
	if len(lines) > 0 {
		sendOpsList(ctx, event, key, lines)
	}
}

func noticeTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }
