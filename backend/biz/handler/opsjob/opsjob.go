// Package opsjob 管理端运维接口：手动触发计费任务、发送测试通知。
// 手写路由，见 internal/app/common_routes.go 注册。
package opsjob

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/cron"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ListJobs GET /v1/admin/billing-jobs 定时任务总览
//
// 后台这一页要回答三个问题，缺一个运维就得去翻服务器日志：
//  1. 任务开没开 —— APP_BILLING_JOBS_ENABLED 关掉时一个都不会跑，
//     而页面照样列得出全部任务，不给这个标记就完全看不出来
//  2. 下次什么时候跑 —— cron 表达式与下次执行时间
//  3. 上次跑得怎么样 —— 成功/失败/跳过、耗时、失败原因
func ListJobs(ctx context.Context, c *app.RequestContext) {
	enabled := globals.Cfg != nil && globals.Cfg.Billing.JobsEnabled

	// 调度器里的实际状态（下次执行时间）。任务被关掉时这里是空的，
	// 前端据此显示「未调度」而不是编一个时间出来。
	sched := map[string]cron.JobInfo{}
	if globals.CronScheduler != nil {
		for _, j := range globals.CronScheduler.Jobs() {
			sched[j.Name] = j
		}
	}

	// 每个任务的最近一次执行。一条 SQL 取全部，不按任务逐条查。
	type lastRun struct {
		Status     int16  `json:"status"`
		Trigger    string `json:"trigger"`
		StartedAt  string `json:"started_at"`
		DurationMs int64  `json:"duration_ms"`
		Message    string `json:"message"`
	}
	last := map[string]lastRun{}
	if globals.DB != nil && globals.DB.Pool != nil {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT DISTINCT ON (job_name)
			       job_name, status, trigger, duration_ms, message,
			       to_char(started_at, 'YYYY-MM-DD HH24:MI:SS')
			FROM job_runs
			ORDER BY job_name, started_at DESC`)
		if err != nil {
			hlog.CtxWarnf(ctx, "[JOBS] 查询最近执行失败: %v", err)
		} else {
			for rows.Next() {
				var name string
				var lr lastRun
				if err := rows.Scan(&name, &lr.Status, &lr.Trigger,
					&lr.DurationMs, &lr.Message, &lr.StartedAt); err == nil {
					last[name] = lr
				}
			}
			rows.Close()
		}
	}

	list := make([]map[string]any, 0, 24)
	for _, m := range billing_engine.JobMetas() {
		item := map[string]any{
			"name": m.Name, "title": m.Title, "desc": m.Desc, "spec": m.Spec,
			"scheduled": false, "next_run_at": "",
		}
		if j, ok := sched[m.Name]; ok {
			item["scheduled"] = true
			if !j.Next.IsZero() {
				item["next_run_at"] = j.Next.Format("2006-01-02 15:04:05")
			}
		}
		if lr, ok := last[m.Name]; ok {
			item["last_run"] = lr
		}
		list = append(list, item)
	}

	utils.Ok(ctx, c, code.Success, map[string]any{
		"list": list, "count": len(list), "jobs_enabled": enabled,
	})
}

// ListJobRuns GET /v1/admin/billing-jobs/runs?name=&limit=
// 执行历史。出账没出、欠费没停机时，先看这里而不是翻日志——
// 日志按天滚动，跨天就很难查了。
func ListJobRuns(ctx context.Context, c *app.RequestContext) {
	name := c.Query("name")
	limit := 100
	if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, job_name, trigger, status, duration_ms, message, operator_id,
		       to_char(started_at, 'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(to_char(finished_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM job_runs
		WHERE ($1 = '' OR job_name = $1)
		ORDER BY started_at DESC LIMIT $2`, name, limit)
	if err != nil {
		hlog.CtxErrorf(ctx, "[JOBS] 查询执行历史失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()

	list := []map[string]any{}
	for rows.Next() {
		var (
			id, dur, opID         int64
			jobName, trig, msg    string
			startedAt, finishedAt string
			status                int16
		)
		if err := rows.Scan(&id, &jobName, &trig, &status, &dur, &msg, &opID,
			&startedAt, &finishedAt); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "job_name": jobName, "trigger": trig, "status": status,
			"duration_ms": dur, "message": msg, "operator_id": opID,
			"started_at": startedAt, "finished_at": finishedAt,
		})
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// RunJob POST /v1/admin/billing-jobs/:name/run 手动补跑一个计费任务
func RunJob(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	if err := billing_engine.RunJob(ctx, name, utils.CurrentAdminID(c)); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// CreateInvoice POST /v1/admin/invoices 管理端手工出账
//
// body: {"tenant_id":1,"due_days":7,"remark":"线下服务费",
//
//	"items":[{"description":"迁移服务","amount":"500.00","service_instance_id":12}]}
//
// 用途：线下服务 / 调整 / 补收，不必等定时任务出账（product-decisions.md §8）。
func CreateInvoice(ctx context.Context, c *app.RequestContext) {
	var req billing_engine.ManualInvoiceReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	data, ret := billing_engine.CreateManualInvoice(ctx, &req)
	utils.Ok(ctx, c, ret, data)
}

// testNotifySubject / testNotifyContent 测试通知的**固定**正文。
//
// 正文写死、不接受请求里的 subject/content：这个接口能往任意邮箱/手机号
// 发一条平台署名的消息，正文可控就等于给了管理员账号一个挂着平台品牌的
// 群发通道——钓鱼邮件、垃圾短信都从这里出，落到收件人眼里是平台发的。
// 测试渠道连通性只需要"能不能收到"，一句固定文案就够了。
const (
	testNotifySubject = "通知渠道测试"
	testNotifyContent = "这是一条来自紫薇 IDC 业务管理系统的测试通知，收到即表示通知渠道配置正确。"

	// testNotifyInterval 同一管理员两次测试之间的最小间隔。
	// 没有它，正文固定也挡不住"对同一个手机号连发一千条"的骚扰式滥用，
	// 而每条短信还都是平台在付钱。
	testNotifyInterval = 60 * time.Second
)

// TestNotify POST /v1/admin/notifications/test
// body: {"email":"a@b.com","phone":"138...","channels":["wecom"]}
// 用途：配好渠道后立即验证是否真的能送达（不依赖等待定时任务）。
// channels 可选：只测这几个插件（插件管理页的「发送测试」按钮传自己的名字）；
// 留空则发全部已启用渠道。钉钉/企微/Webhook 不需要收件人，notify.test 事件
// 在运营白名单里恒放行（notify_service.opsWantsEvent）。
//
// 返回 delivered（至少一个渠道成功）与 results（每个渠道成功/失败/跳过与原因，
// 插件报的错原话回给前端，比如"机器人 key 未配置"、"errcode=93000 invalid webhook url"）。
//
// subject/content 即使传了也会被忽略，见上面常量的说明。
func TestNotify(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Email    string   `json:"email"`
		Phone    string   `json:"phone"`
		Channels []string `json:"channels"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !claimTestNotifySlot(ctx, utils.CurrentAdminID(c)) {
		utils.Error(ctx, c, code.RateLimitExceeded)
		return
	}
	ok, results := notify_service.DispatchResults(ctx, &notify_service.Notice{
		Event:     notify_service.EventNotifyTest,
		Subject:   testNotifySubject,
		Content:   testNotifyContent,
		ToEmail:   b.Email,
		ToPhone:   b.Phone,
		Channels:  b.Channels,
		SkipNoRcp: true,
	})
	if results == nil {
		results = []notify_service.ChannelResult{}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"delivered": ok, "results": results})
}

// claimTestNotifySlot 每个管理员 60 秒一次的令牌，SetNX 抢到才放行。
//
// 缓存不可用时 fail-closed（拒绝）：这跟 open api 的 nonce 不一样——
// 那边挡住就是整条对接停摆，这边挡住只是"测试按钮暂时点不了"，
// 而放行的代价是一条真金白银的短信通道敞着。宁可少测一次。
// adminID 取不到同样拒绝：限不住的调用等于没限。
func claimTestNotifySlot(ctx context.Context, adminID int64) bool {
	if adminID <= 0 {
		hlog.CtxErrorf(ctx, "opsjob: 测试通知取不到操作员身份，拒绝")
		return false
	}
	if globals.CacheClient == nil {
		hlog.CtxErrorf(ctx, "opsjob: 缓存未初始化，测试通知限流无法生效，拒绝 admin_id=%d", adminID)
		return false
	}
	ok, err := globals.CacheClient.SetNX(ctx,
		"opsjob:test-notify:"+strconv.FormatInt(adminID, 10), "1", testNotifyInterval)
	if err != nil {
		hlog.CtxErrorf(ctx, "opsjob: 测试通知限流写入失败，拒绝 admin_id=%d: %v", adminID, err)
		return false
	}
	return ok
}
