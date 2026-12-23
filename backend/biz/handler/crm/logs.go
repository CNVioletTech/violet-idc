package crm

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

type activityRow struct {
	Source    string `json:"source"`     // login / instance / admin
	Time      string `json:"time"`       // 发生时间
	Action    string `json:"action"`     // 动作标识（login.success / power.start / impersonate ...）
	Desc      string `json:"desc"`       // 人话描述
	Result    string `json:"result"`     // ok / fail
	Error     string `json:"error"`      // 失败原因
	Actor     string `json:"actor"`      // 谁做的
	ActorType string `json:"actor_type"` // user / admin / system / openapi
	Ip        string `json:"ip"`
	RefType   string `json:"ref_type"` // instance / operation
	RefId     int64  `json:"ref_id"`
}

// activityCTE 三张日志表按租户收拢成同一列集。$1 = tenant_id。
const activityCTE = `
	WITH ev AS (
		SELECT 'login' AS source, lr.created_at AS ts,
		       CASE WHEN lr.login_type = 3 THEN 'login.impersonate'
		            WHEN lr.result = 1 THEN 'login.success' ELSE 'login.fail' END AS action,
		       CASE WHEN lr.login_type = 3 THEN COALESCE(lr.comments, '管理员以该客户身份登录')
		            WHEN lr.result = 1 THEN '客户登录成功'
		            ELSE '客户登录失败' END AS descr,
		       CASE WHEN lr.result = 1 THEN 'ok' ELSE 'fail' END AS result,
		       COALESCE(lr.fail_reason, '') AS err,
		       lr.username AS actor, 'user' AS actor_type,
		       host(lr.ip) AS ip, '' AS ref_type, 0::bigint AS ref_id
		  FROM login_records lr
		 WHERE lr.tenant_id = $1 AND lr.subject_type = 'user'
		UNION ALL
		SELECT 'instance', al.created_at, al.action,
		       '实例 #' || al.service_instance_id || ' ' || al.action,
		       al.result, al.error, al.actor_name, al.actor_type, al.ip,
		       'instance', al.service_instance_id
		  FROM instance_action_logs al
		 WHERE al.tenant_id = $1
		UNION ALL
		SELECT 'admin', op.created_at, op.module,
		       op.description,
		       CASE WHEN op.status = 0 THEN 'ok' ELSE 'fail' END,
		       COALESCE(op.error, ''),
		       COALESCE((SELECT a.username FROM admins a WHERE a.id = op.user_id), '#' || op.user_id),
		       'admin', COALESCE(op.ip, ''), 'operation', op.id
		  FROM operation_records op
		 WHERE op.tenant_id = $1 AND op.tenant_id <> 0
	)`

// ActivityLogs GET /api/v1/admin/tenants/:id/activity-logs?page=&limit=&keyword=&source=&start=&end=
//
// 客户维度的事件流：把三张各自为政的日志按租户收拢成一条时间线——
//   - login_records         客户登录成功/失败（含模拟登录）
//   - instance_action_logs  对该租户实例的所有动作（含 cron 自动暂停/删除、开通渠道调用失败原因）
//   - operation_records     tenant_id 指向该租户的管理员留痕（调证、模拟登录等显式审计）
//
// 排障时"客户说机器被停了"直接在这里看是谁、什么时候、为什么。
func ActivityLogs(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	page, limit := pageArgs(c)

	args := []any{tid}
	where := " WHERE 1=1"
	if v := strings.TrimSpace(c.Query("source")); v != "" {
		args = append(args, v)
		where += " AND source = $" + strconv.Itoa(len(args))
	}
	if v := strings.TrimSpace(c.Query("keyword")); v != "" {
		args = append(args, "%"+v+"%")
		n := "$" + strconv.Itoa(len(args))
		where += " AND (descr ILIKE " + n + " OR action ILIKE " + n + " OR err ILIKE " + n + " OR actor ILIKE " + n + " OR ip ILIKE " + n + ")"
	}
	if v := strings.TrimSpace(c.Query("start")); v != "" {
		args = append(args, v)
		where += " AND ts >= $" + strconv.Itoa(len(args)) + "::timestamptz"
	}
	if v := strings.TrimSpace(c.Query("end")); v != "" {
		args = append(args, v)
		where += " AND ts <= $" + strconv.Itoa(len(args)) + "::timestamptz"
	}

	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, activityCTE+` SELECT COUNT(*) FROM ev`+where, args...).Scan(&total)

	list := []activityRow{}
	rows, err := globals.DB.Pool.Query(ctx, activityCTE+`
		SELECT source, to_char(ts, '`+timeFmt+`'), action, descr, result, err, actor, actor_type, ip, ref_type, ref_id
		  FROM ev`+where+`
		 ORDER BY ts DESC LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r activityRow
			if rows.Scan(&r.Source, &r.Time, &r.Action, &r.Desc, &r.Result, &r.Error, &r.Actor, &r.ActorType, &r.Ip, &r.RefType, &r.RefId) == nil {
				list = append(list, r)
			}
		}
	}
	utils.SuccessPage(ctx, c, code.CrmSuccess, total, list)
}

type notifyLogRow struct {
	Id        int64  `json:"id"`
	Event     string `json:"event"`
	Channel   string `json:"channel"`
	Recipient string `json:"recipient"`
	Subject   string `json:"subject"`
	Content   string `json:"content"`
	Status    int16  `json:"status"`
	Error     string `json:"error"`
	CreatedAt string `json:"created_at"`
}

// NotificationLogs GET /api/v1/admin/tenants/:id/notification-logs?channel=&status=&keyword=&page=&limit=
//
// notification_logs 之前只写不读：dispatch 每次外发都落一条（含失败原因），
// 但没有任何接口能查，客户说"没收到短信"只能进库翻。这里按租户 + 渠道给出来。
func NotificationLogs(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	page, limit := pageArgs(c)
	args := []any{tid}
	where := "tenant_id = $1"
	subject, content, errText := notify_service.LogColumn("", "subject"), notify_service.LogColumn("", "content"), notify_service.LogColumn("", "error")
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		args = append(args, ch)
		where += " AND channel = $" + strconv.Itoa(len(args))
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if v, err := strconv.Atoi(st); err == nil {
			args = append(args, v)
			where += " AND status = $" + strconv.Itoa(len(args))
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		args = append(args, "%"+kw+"%")
		n := "$" + strconv.Itoa(len(args))
		where += " AND (" + subject + " ILIKE " + n + " OR " + content + " ILIKE " + n + " OR recipient ILIKE " + n + " OR event ILIKE " + n + ")"
	}
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM notification_logs WHERE `+where, args...).Scan(&total)

	list := []notifyLogRow{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, event, channel, recipient, `+subject+`, LEFT(`+content+`, 500), status, `+errText+`, to_char(created_at, '`+timeFmt+`')
		  FROM notification_logs WHERE `+where+`
		 ORDER BY id DESC LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r notifyLogRow
			if rows.Scan(&r.Id, &r.Event, &r.Channel, &r.Recipient, &r.Subject, &r.Content, &r.Status, &r.Error, &r.CreatedAt) == nil {
				list = append(list, r)
			}
		}
	}
	// 渠道清单给前端做子页签（只列该租户真实出现过的渠道）
	channels := []string{}
	crows, err := globals.DB.Pool.Query(ctx,
		`SELECT DISTINCT channel FROM notification_logs WHERE tenant_id = $1 ORDER BY channel`, tid)
	if err == nil {
		defer crows.Close()
		for crows.Next() {
			var ch string
			if crows.Scan(&ch) == nil {
				channels = append(channels, ch)
			}
		}
	}
	utils.Ok(ctx, c, code.CrmSuccess, map[string]any{"list": list, "count": total, "channels": channels})
}
