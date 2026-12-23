// Package logcenter 管理端「日志中心」：把散落在各表的流水按同一套分页/筛选口径读出来。
//
// 之前这些表要么只写不读（notification_logs / instance_action_logs 全局视角），
// 要么只有按某个实体钻取的接口（工单/实例/租户详情里的页签），要么只有一个
// 无分页的"最近 N 条"（api_call_logs / job_runs）。客户说"没收到短信"、运维说
// "昨晚的出账跑了没"，都得进库翻。这里统一给出来，全部手写路由，
// 见 internal/app/common_routes.go；权限点见 tools/seed/seedmenu 的 logs 段。
package logcenter

import (
	"bytes"
	"context"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

const timeFmt = "YYYY-MM-DD HH24:MI:SS"

// query 累积 WHERE 片段与参数，避免手数 $n。
type query struct {
	where []string
	args  []any
}

func (q *query) add(cond string, v any) {
	q.args = append(q.args, v)
	q.where = append(q.where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(q.args))))
}

// eq 非空才加条件（等值）。
func (q *query) eq(col, v string) {
	if v = strings.TrimSpace(v); v != "" {
		q.add(col+" = ?", v)
	}
}

// eqInt 大于 0 才加条件。
func (q *query) eqInt(col, v string) {
	if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n > 0 {
		q.add(col+" = ?", n)
	}
}

// like 关键字模糊匹配多列（OR）。
func (q *query) like(kw string, cols ...string) {
	if kw = strings.TrimSpace(kw); kw == "" {
		return
	}
	q.args = append(q.args, "%"+kw+"%")
	n := "$" + strconv.Itoa(len(q.args))
	parts := make([]string, 0, len(cols))
	for _, c := range cols {
		parts = append(parts, c+" ILIKE "+n)
	}
	q.where = append(q.where, "("+strings.Join(parts, " OR ")+")")
}

func (q *query) sql() string {
	if len(q.where) == 0 {
		return "TRUE"
	}
	return strings.Join(q.where, " AND ")
}

func pageArgs(c *app.RequestContext) (page, limit int) {
	page, _ = strconv.Atoi(c.Query("page"))
	limit, _ = strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	return
}

// paged 通用分页查询：countSQL/listSQL 的 WHERE 由 q 提供，行由 scan 解出。
func paged(ctx context.Context, c *app.RequestContext, q *query, from, selectCols, orderBy string, scan func(rows pgx.Rows) (any, error)) {
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	page, limit := pageArgs(c)
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM `+from+` WHERE `+q.sql(), q.args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "[logcenter] count failed: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	list := []any{}
	if total > 0 {
		rows, err := globals.DB.Pool.Query(ctx,
			`SELECT `+selectCols+` FROM `+from+` WHERE `+q.sql()+` ORDER BY `+orderBy+
				` LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), q.args...)
		if err != nil {
			hlog.CtxErrorf(ctx, "[logcenter] query failed: %v", err)
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scan(rows)
			if err != nil {
				hlog.CtxWarnf(ctx, "[logcenter] scan failed: %v", err)
				continue
			}
			list = append(list, r)
		}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// ---------------------------------------------------------------- 通知外发（邮件 / 短信 / 其他渠道）

type notifyLogRow struct {
	Id         int64  `json:"id"`
	TenantId   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	Event      string `json:"event"`
	Channel    string `json:"channel"`
	Recipient  string `json:"recipient"`
	Subject    string `json:"subject"`
	Content    string `json:"content"`
	Status     int16  `json:"status"`
	Error      string `json:"error"`
	CreatedAt  string `json:"created_at"`
}

// Notifications GET /api/v1/admin/logs/notifications?channel=&status=&event=&tenant_id=&keyword=&page=&limit=
//
// channel 取 email / sms 精确匹配；取 other 表示"除邮件短信之外的渠道"（钉钉/企微/webhook…），
// 前端「推送日志」用它。status: 1 成功 / -1 失败 / 0 待发。
func Notifications(ctx context.Context, c *app.RequestContext) {
	q := &query{}
	switch ch := strings.TrimSpace(c.Query("channel")); ch {
	case "":
	case "other":
		q.where = append(q.where, "l.channel NOT IN ('email','sms')")
	default:
		q.eq("l.channel", ch)
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if v, err := strconv.Atoi(st); err == nil {
			q.add("l.status = ?", v)
		}
	}
	q.eq("l.event", c.Query("event"))
	q.eqInt("l.tenant_id", c.Query("tenant_id"))
	subject, content, errText := notify_service.LogColumn("l", "subject"), notify_service.LogColumn("l", "content"), notify_service.LogColumn("l", "error")
	q.like(c.Query("keyword"), subject, "l.recipient", errText, "t.name", content)
	paged(ctx, c, q, "notification_logs l LEFT JOIN tenants t ON t.id = l.tenant_id",
		`l.id, l.tenant_id, COALESCE(t.name,''), l.event, l.channel, l.recipient, `+subject+`,
		 LEFT(`+content+`, 4000), l.status, `+errText+`, to_char(l.created_at, '`+timeFmt+`')`,
		"l.id DESC",
		func(rows pgx.Rows) (any, error) {
			var r notifyLogRow
			err := rows.Scan(&r.Id, &r.TenantId, &r.TenantName, &r.Event, &r.Channel, &r.Recipient,
				&r.Subject, &r.Content, &r.Status, &r.Error, &r.CreatedAt)
			return r, err
		})
}

// ---------------------------------------------------------------- 站内信

type inboxRow struct {
	Id         int64  `json:"id"`
	TenantId   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	Event      string `json:"event"`
	Title      string `json:"title"`
	Content    string `json:"content"`
	ReadAt     string `json:"read_at"`
	CreatedAt  string `json:"created_at"`
}

// Inbox GET /api/v1/admin/logs/inbox?event=&tenant_id=&read=&keyword=&page=&limit=
// read: 1 已读 / 0 未读 / 空不筛。
func Inbox(ctx context.Context, c *app.RequestContext) {
	q := &query{}
	q.eq("m.event", c.Query("event"))
	q.eqInt("m.tenant_id", c.Query("tenant_id"))
	switch strings.TrimSpace(c.Query("read")) {
	case "1":
		q.where = append(q.where, "m.read_at IS NOT NULL")
	case "0":
		q.where = append(q.where, "m.read_at IS NULL")
	}
	q.like(c.Query("keyword"), "m.title", "m.content", "t.name")
	paged(ctx, c, q, "tenant_messages m LEFT JOIN tenants t ON t.id = m.tenant_id",
		`m.id, m.tenant_id, COALESCE(t.name,''), m.event, m.title, LEFT(m.content, 4000),
		 COALESCE(to_char(m.read_at, '`+timeFmt+`'), ''), to_char(m.created_at, '`+timeFmt+`')`,
		"m.id DESC",
		func(rows pgx.Rows) (any, error) {
			var r inboxRow
			err := rows.Scan(&r.Id, &r.TenantId, &r.TenantName, &r.Event, &r.Title, &r.Content, &r.ReadAt, &r.CreatedAt)
			return r, err
		})
}

// ---------------------------------------------------------------- 开放 API 调用

type apiCallRow struct {
	Id         int64  `json:"id"`
	ApiKeyId   int64  `json:"api_key_id"`
	KeyCode    string `json:"key_code"`
	TenantId   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	StatusCode int32  `json:"status_code"`
	BizCode    int32  `json:"biz_code"`
	DurationMs int32  `json:"duration_ms"`
	ClientIp   string `json:"client_ip"`
	CreatedAt  string `json:"created_at"`
}

// ApiCalls GET /api/v1/admin/logs/api-calls?key_code=&tenant_id=&method=&result=&keyword=&page=&limit=
// result: ok（HTTP 2xx 且业务码 0）/ error（其余）。
// 早先落库的行里成功调用记的是各模块成功码（60500 等），筛选按成功码清单算，回给前端时归一成 0。
func ApiCalls(ctx context.Context, c *app.RequestContext) {
	q := &query{}
	q.eq("l.key_code", c.Query("key_code"))
	q.eqInt("l.tenant_id", c.Query("tenant_id"))
	q.eq("l.method", strings.ToUpper(c.Query("method")))
	switch strings.TrimSpace(c.Query("result")) {
	case "ok":
		q.add("l.status_code BETWEEN 200 AND 299 AND l.biz_code = ANY(?)", code.SuccessCodeList())
	case "error":
		q.add("(l.status_code < 200 OR l.status_code > 299 OR NOT (l.biz_code = ANY(?)))", code.SuccessCodeList())
	}
	q.like(c.Query("keyword"), "l.path", "l.client_ip", "l.key_code", "t.name")
	paged(ctx, c, q, "api_call_logs l LEFT JOIN tenants t ON t.id = l.tenant_id",
		`l.id, l.api_key_id, l.key_code, l.tenant_id, COALESCE(t.name,''), l.method, l.path,
		 l.status_code, l.biz_code, l.duration_ms, l.client_ip, to_char(l.created_at, '`+timeFmt+`')`,
		"l.id DESC",
		func(rows pgx.Rows) (any, error) {
			var r apiCallRow
			err := rows.Scan(&r.Id, &r.ApiKeyId, &r.KeyCode, &r.TenantId, &r.TenantName, &r.Method, &r.Path,
				&r.StatusCode, &r.BizCode, &r.DurationMs, &r.ClientIp, &r.CreatedAt)
			r.BizCode = code.LoggedFailureCode(r.BizCode)
			return r, err
		})
}

// ---------------------------------------------------------------- 定时任务执行

type jobRunRow struct {
	Id         int64  `json:"id"`
	JobName    string `json:"job_name"`
	Trigger    string `json:"trigger"`
	Status     int16  `json:"status"`
	DurationMs int64  `json:"duration_ms"`
	Message    string `json:"message"`
	OperatorId int64  `json:"operator_id"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
}

// JobRuns GET /api/v1/admin/logs/jobs?name=&status=&trigger=&keyword=&page=&limit=
// 与 /billing-jobs/runs 同源（job_runs），这里带分页与筛选，供日志中心整页浏览。
func JobRuns(ctx context.Context, c *app.RequestContext) {
	q := &query{}
	q.eq("job_name", c.Query("name"))
	q.eq("trigger", c.Query("trigger"))
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		if v, err := strconv.Atoi(st); err == nil {
			q.add("status = ?", v)
		}
	}
	q.like(c.Query("keyword"), "message", "job_name")
	paged(ctx, c, q, "job_runs",
		`id, job_name, trigger, status, duration_ms, COALESCE(message,''), COALESCE(operator_id,0),
		 to_char(started_at, '`+timeFmt+`'), COALESCE(to_char(finished_at, '`+timeFmt+`'), '')`,
		"started_at DESC, id DESC",
		func(rows pgx.Rows) (any, error) {
			var r jobRunRow
			err := rows.Scan(&r.Id, &r.JobName, &r.Trigger, &r.Status, &r.DurationMs, &r.Message, &r.OperatorId, &r.StartedAt, &r.FinishedAt)
			return r, err
		})
}

// ---------------------------------------------------------------- 实例操作

type instanceActionRow struct {
	Id           int64  `json:"id"`
	InstanceId   int64  `json:"service_instance_id"`
	InstanceName string `json:"instance_name"`
	Identifier   string `json:"identifier"`
	TenantId     int64  `json:"tenant_id"`
	TenantName   string `json:"tenant_name"`
	ActorType    string `json:"actor_type"`
	ActorId      int64  `json:"actor_id"`
	ActorName    string `json:"actor_name"`
	Ip           string `json:"ip"`
	Action       string `json:"action"`
	Params       string `json:"params"`
	Result       string `json:"result"`
	Error        string `json:"error"`
	DurationMs   int32  `json:"duration_ms"`
	TaskId       int64  `json:"task_id"`
	CreatedAt    string `json:"created_at"`
}

// InstanceActions GET /api/v1/admin/logs/instance-actions?instance_id=&tenant_id=&action=&actor_type=&result=&keyword=&page=&limit=
// 实例详情页的「操作日志」页签是按实例看；这里是全局视角，查"谁在到处重装/关机"。
func InstanceActions(ctx context.Context, c *app.RequestContext) {
	q := &query{}
	q.eqInt("l.service_instance_id", c.Query("instance_id"))
	q.eqInt("l.tenant_id", c.Query("tenant_id"))
	q.eq("l.action", c.Query("action"))
	q.eq("l.actor_type", c.Query("actor_type"))
	q.eq("l.result", c.Query("result"))
	q.like(c.Query("keyword"), "l.actor_name", "l.ip", "l.error", "si.name", "si.identifier", "t.name")
	paged(ctx, c, q,
		"instance_action_logs l LEFT JOIN service_instances si ON si.id = l.service_instance_id LEFT JOIN tenants t ON t.id = l.tenant_id",
		`l.id, l.service_instance_id, COALESCE(si.name,''), COALESCE(si.identifier,''), l.tenant_id, COALESCE(t.name,''),
		 COALESCE(l.actor_type,''), COALESCE(l.actor_id,0), COALESCE(l.actor_name,''), COALESCE(l.ip,''), l.action,
		 COALESCE(l.params::text,''), COALESCE(l.result,''), COALESCE(l.error,''), COALESCE(l.duration_ms,0),
		 COALESCE(l.task_id,0), to_char(l.created_at, '`+timeFmt+`')`,
		"l.id DESC",
		func(rows pgx.Rows) (any, error) {
			var r instanceActionRow
			err := rows.Scan(&r.Id, &r.InstanceId, &r.InstanceName, &r.Identifier, &r.TenantId, &r.TenantName,
				&r.ActorType, &r.ActorId, &r.ActorName, &r.Ip, &r.Action, &r.Params, &r.Result, &r.Error,
				&r.DurationMs, &r.TaskId, &r.CreatedAt)
			return r, err
		})
}

// ---------------------------------------------------------------- 系统日志（应用日志文件尾部）

// hlog 默认格式：2026/09/02 14:30:29.567444 dispatch.go:166: [Warn] message
var logLineRe = regexp.MustCompile(`^(\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2})(?:\.\d+)? (\S+?): \[(\w+)\] (.*)$`)

// tailBytes 最多从文件尾部读这么多再切行；再往前的历史去服务器看滚动文件。
const tailBytes = 4 << 20

type sysLogLine struct {
	Time   string `json:"time"`
	Source string `json:"source"`
	Level  string `json:"level"`
	Msg    string `json:"msg"`
}

// SystemLog GET /api/v1/admin/logs/system?lines=&level=&keyword=
//
// 读应用日志文件（APP_OBSERVABILITY_LOGGING_FILE_PATH）的尾部，按级别/关键字过滤后
// 返回最后 lines 行。不是数据库表——所以没有分页，只有"最近多少行"。
// 关掉文件日志（ENABLE_FILE=false）的环境会返回 enabled=false。
func SystemLog(ctx context.Context, c *app.RequestContext) {
	want, _ := strconv.Atoi(c.Query("lines"))
	if want <= 0 {
		want = 200
	}
	if want > 2000 {
		want = 2000
	}
	level := strings.ToLower(strings.TrimSpace(c.Query("level")))
	kw := strings.ToLower(strings.TrimSpace(c.Query("keyword")))

	resp := map[string]any{"enabled": false, "list": []sysLogLine{}, "file": "", "size": int64(0), "truncated": false}
	cfg := globals.Cfg
	if cfg == nil || !cfg.Observability.Logging.EnableFile {
		utils.Ok(ctx, c, code.Success, resp)
		return
	}
	path := cfg.Observability.Logging.FilePath
	resp["enabled"] = true
	resp["file"] = path

	f, err := os.Open(path)
	if err != nil {
		hlog.CtxWarnf(ctx, "[logcenter] open log file failed: %v", err)
		utils.Ok(ctx, c, code.Success, resp)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		utils.Ok(ctx, c, code.Success, resp)
		return
	}
	size := st.Size()
	resp["size"] = size
	start := int64(0)
	if size > tailBytes {
		start = size - tailBytes
		resp["truncated"] = true
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		utils.Ok(ctx, c, code.Success, resp)
		return
	}
	if start > 0 {
		// 掐掉尾部读到的第一行——多半是半行
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	lines := bytes.Split(buf, []byte("\n"))
	out := make([]sysLogLine, 0, want)
	// 从后往前扫，凑够 want 行就停，多余的不解析
	for i := len(lines) - 1; i >= 0 && len(out) < want; i-- {
		raw := strings.TrimRight(string(lines[i]), "\r")
		if raw == "" {
			continue
		}
		l := parseLogLine(raw)
		if level != "" && strings.ToLower(l.Level) != level {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(raw), kw) {
			continue
		}
		out = append(out, l)
	}
	// 翻回正序（旧 → 新），前端直接按顺序渲染
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	resp["list"] = out
	utils.Ok(ctx, c, code.Success, resp)
}

func parseLogLine(raw string) sysLogLine {
	if m := logLineRe.FindStringSubmatch(raw); m != nil {
		return sysLogLine{Time: m[1], Source: m[2], Level: m[3], Msg: m[4]}
	}
	// 多行日志的续行 / 非 hlog 输出：原样给出，级别留空
	return sysLogLine{Msg: raw}
}
