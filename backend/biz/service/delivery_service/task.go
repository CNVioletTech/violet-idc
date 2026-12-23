package delivery_service

// 开通任务集中管理（B4）：列表按「阶段」筛、手动重试、备注、关闭。
//
// 阶段（stage）全部按 provision_tasks 现有字段推算，不改执行路径、不加状态值：
//
//	queued    排队中   status = queued
//	running   执行中   status = running / polling（渠道异步开通，等就绪）
//	retrying  重试中   status = failed 且 attempts < max_attempts（等退避到期自动再试）
//	manual    待人工   status = failed 且重试已用尽，且没被关闭
//	closed    已关闭   status = failed 且重试已用尽，且有人关闭了（带关闭原因）
//	succeeded 已完成   status = succeeded（待人工的任务手动重试成功后也归这里）
//	cancelled 已取消   status = cancelled（实例已退订 / 已不存在，执行器自己放弃的）
//
// 另有一个与阶段无关的标记 skipped_with_channel：开通任务被当成「没有渠道」跳过、
// 直接自动激活（result.skipped 且 result.auto_activated），而商品**现在**的资源类型配了开通渠道
// （provisioner_type 不是空、不是 manual）。多半是接入点或插件被停用时下的单，实例并没有真的开出来。
// 这里只展示和筛选，不改执行路径。
//
// 生命周期同步（暂停 / 解除暂停 / 退订释放 / 变配 / 续费同步）上游失败也落成任务进这里（见
// service_instance_service/lifecycle_sync.go），列表多三个字段：trigger（触发来源：欠费、到期、客户退订……）、
// channel_unavailable（最近一次失败是不是「开通渠道不可用」）、upstream_called（是否真发到过上游）。
//
// 人的动作（备注、关闭）记在 provision_task_reviews；手动重试走
// service_instance_service.RetryTaskByID（次数清零重排，之后照原退避策略走）。

import (
	"context"
	"errors"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// 阶段。
const (
	StageQueued    = "queued"
	StageRunning   = "running"
	StageRetrying  = "retrying"
	StageManual    = "manual"
	StageClosed    = "closed"
	StageSucceeded = "succeeded"
	StageCancelled = "cancelled"
)

// StageLabels 阶段的中文名（前端也可以自己映射）。
var StageLabels = map[string]string{
	StageQueued: "排队中", StageRunning: "执行中", StageRetrying: "重试中", StageManual: "待人工",
	StageClosed: "已关闭", StageSucceeded: "已完成", StageCancelled: "已取消",
}

// VerbLabels 任务动词的中文名。
var VerbLabels = map[string]string{
	entity.TaskVerbProvision: "开通", entity.TaskVerbSync: "同步信息", entity.TaskVerbChangePlan: "变配",
	entity.TaskVerbSuspend: "暂停", entity.TaskVerbUnsuspend: "解除暂停", entity.TaskVerbTerminate: "退订释放",
	entity.TaskVerbRenew: "续费同步", entity.TaskVerbTransfer: "过户改归属",
}

// stageSQL 阶段推算（t = provision_tasks，r = provision_task_reviews）。
const stageSQL = `CASE
	WHEN t.status = 'queued' THEN 'queued'
	WHEN t.status IN ('running', 'polling') THEN 'running'
	WHEN t.status = 'failed' AND t.attempts < t.max_attempts THEN 'retrying'
	WHEN t.status = 'failed' AND r.closed_at IS NOT NULL THEN 'closed'
	WHEN t.status = 'failed' THEN 'manual'
	ELSE t.status END`

// channelUnavailableSQL 最近一次失败是「开通渠道不可用」（与开通修复、生命周期同步同一个前缀）。
const channelUnavailableSQL = `(t.last_error LIKE '开通渠道不可用%')`

// skippedSQL 「有渠道却被跳过并自动激活」（t、crt 见 taskFrom）。
//
// 结果里的键都要 COALESCE：正常开通成功的任务结果里没有 skipped 键（只有跳过时才写），不包的话这一列是 NULL，
// 列表 / 详情扫进 bool 报错、整页「系统错误」，阶段计数也把这些任务漏掉（2.6.0.0 升级演练发现）。
const skippedSQL = `(t.verb = 'provision' AND t.status = 'succeeded'
	AND COALESCE(t.result->>'skipped', '') = 'true' AND COALESCE(t.result->>'auto_activated', '') = 'true'
	AND COALESCE(crt.provisioner_type, '') NOT IN ('', 'manual'))`

// taskFrom 列表、计数共用的 FROM（各表都是 LEFT JOIN，任务行一条不少）。
const taskFrom = `
	  FROM provision_tasks t
	  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
	  LEFT JOIN service_instances si ON si.id = t.service_instance_id
	  LEFT JOIN products p ON p.id = si.product_id
	  LEFT JOIN cloud_resource_types crt ON crt.id = p.resource_type_id
	  LEFT JOIN tenants tn ON tn.id = t.tenant_id
	  LEFT JOIN service_instance_hosts h ON h.service_instance_id = t.service_instance_id`

// TaskReview 人工处理记录。
type TaskReview struct {
	Note        string `json:"note"`
	NoteBy      int64  `json:"note_by"`
	NoteAt      string `json:"note_at"`
	ClosedAt    string `json:"closed_at"`
	ClosedBy    int64  `json:"closed_by"`
	CloseReason string `json:"close_reason"`
}

// TaskItem 列表里的一条任务。
type TaskItem struct {
	ID                int64      `json:"id"`
	ServiceInstanceID int64      `json:"service_instance_id"`
	InstanceName      string     `json:"instance_name"`
	InstanceStatus    int16      `json:"instance_status"`
	ProductID         int64      `json:"product_id"`
	ProductName       string     `json:"product_name"`
	TenantID          int64      `json:"tenant_id"`
	TenantName        string     `json:"tenant_name"`
	OrderID           int64      `json:"order_id"`
	Verb              string     `json:"verb"`
	VerbLabel         string     `json:"verb_label"`
	Status            string     `json:"status"`
	Stage             string     `json:"stage"`
	StageLabel        string     `json:"stage_label"`
	Attempts          int        `json:"attempts"`
	MaxAttempts       int        `json:"max_attempts"`
	LastError         string     `json:"last_error"`
	NextRunAt         string     `json:"next_run_at"`
	StartedAt         string     `json:"started_at"`
	FinishedAt        string     `json:"finished_at"`
	ActorType         string     `json:"actor_type"`
	ActorID           int64      `json:"actor_id"`
	Provisioner       string     `json:"provisioner"`
	EndpointID        int64      `json:"endpoint_id"`
	CreatedAt         string     `json:"created_at"`
	UpdatedAt         string     `json:"updated_at"`
	Review            TaskReview `json:"review"`
	// Retryable 能不能手动重试（失败状态的都能）；Closable 能不能关闭（只有待人工的）
	Retryable bool `json:"retryable"`
	Closable  bool `json:"closable"`
	// SkippedWithChannel 商品配了开通渠道，这条开通任务却被当成「没有渠道」跳过并自动激活
	SkippedWithChannel bool `json:"skipped_with_channel"`
	// Trigger 触发来源（admin / customer / overdue / expired / renew / upgrade …，见 TriggerLabels）；开通任务为空
	Trigger      string `json:"trigger"`
	TriggerLabel string `json:"trigger_label"`
	// ChannelUnavailable 最近一次失败是「开通渠道不可用」（插件 / 接入点停用、删除、不一致）：没发到上游，修好渠道后重试即可
	ChannelUnavailable bool `json:"channel_unavailable"`
	// UpstreamCalled 生命周期任务是否真的发到过上游（暂停 / 解除暂停「抵消」规则的依据）
	UpstreamCalled bool `json:"upstream_called"`
	// AutoRequeuedAt 渠道恢复后系统自动重排的时间；没重排过为空（每条任务最多自动重排一次，续费同步从不自动重排）
	AutoRequeuedAt string `json:"auto_requeued_at"`

	// 实例的地域 / 可用区 / 线路（第三步一期）：待人工的任务里直接看到客户选的线路。只是展示，执行路径不看它们。
	// DomainID / DomainName 可用区（实例的 domain_id）；RegionID / RegionName 它的上级地域；RouteID / RouteName 线路，没归线路为 0 / 空串
	DomainID   int64  `json:"domain_id"`
	DomainName string `json:"domain_name"`
	RegionID   int64  `json:"region_id"`
	RegionName string `json:"region_name"`
	RouteID    int64  `json:"route_id"`
	RouteName  string `json:"route_name"`
}

// fillTaskPlacements 批量补任务所属实例的地域 / 可用区 / 线路（整页三次查询，与行数无关）。
func fillTaskPlacements(ctx context.Context, items []*TaskItem) {
	if len(items) == 0 || !dbReady() {
		return
	}
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ServiceInstanceID)
	}
	type place struct {
		zone, region   int64
		zoneN, regionN string
	}
	places := map[int64]place{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, COALESCE(si.domain_id, 0), COALESCE(z.name, ''), COALESCE(g.id, 0), COALESCE(g.name, '')
		  FROM service_instances si
		  LEFT JOIN resource_domains z ON z.id = si.domain_id
		  LEFT JOIN resource_domains g ON g.id = z.parent_id
		 WHERE si.id = ANY($1)`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "delivery: 补开通任务的地域可用区失败: %v", err)
	} else {
		for rows.Next() {
			var id int64
			var p place
			if rows.Scan(&id, &p.zone, &p.zoneN, &p.region, &p.regionN) == nil {
				places[id] = p
			}
		}
		rows.Close()
	}
	routeOf := route_policy.InstanceRouteIDs(ctx, ids)
	rids := make([]int64, 0, len(routeOf))
	for _, r := range routeOf {
		rids = append(rids, r)
	}
	routes := route_policy.LoadMany(ctx, rids)
	for _, it := range items {
		if p, ok := places[it.ServiceInstanceID]; ok && p.zone > 0 {
			it.DomainID, it.DomainName = p.zone, p.zoneN
			if p.region > 0 {
				it.RegionID, it.RegionName = p.region, p.regionN
			} else { // 老数据里直接选成了地域（没有上级）：地域就是它自己
				it.RegionID, it.RegionName = p.zone, p.zoneN
			}
		}
		if r := routes[routeOf[it.ServiceInstanceID]]; r != nil {
			it.RouteID, it.RouteName = r.ID, r.Name
			if it.DomainID == 0 {
				it.DomainID, it.DomainName, it.RegionID, it.RegionName = r.ZoneID, r.ZoneName, r.RegionID, r.RegionName
			}
		}
	}
}

// TaskFilter 列表筛选。
type TaskFilter struct {
	Stage             string
	Verb              string
	ServiceInstanceID int64
	TenantID          int64
	OrderID           int64
	// SkippedWithChannel 只看「有渠道却被跳过并自动激活」的任务
	SkippedWithChannel bool
	// ChannelUnavailable 只看最近一次失败是「开通渠道不可用」的任务
	ChannelUnavailable bool
	// Trigger 按触发来源筛
	Trigger string
	Page    int
	Limit   int
}

const taskSelect = `
	SELECT t.id, t.service_instance_id, COALESCE(si.name, ''), COALESCE(si.status, 0), COALESCE(si.product_id, 0),
	       COALESCE(p.name, ''), t.tenant_id, COALESCE(tn.name, ''), t.order_id, t.verb, t.status, ` + stageSQL + `,
	       t.attempts, t.max_attempts, t.last_error, t.next_run_at, t.started_at, t.finished_at, t.actor_type, t.actor_id,
	       COALESCE(h.provisioner, ''), COALESCE(h.endpoint_id, 0), t.created_at, t.updated_at,
	       COALESCE(r.note, ''), COALESCE(r.note_by, 0), r.note_at, r.closed_at, COALESCE(r.closed_by, 0), COALESCE(r.close_reason, ''),
	       ` + skippedSQL + `, COALESCE(t.request->>'trigger', ''), ` + channelUnavailableSQL + `,
	       COALESCE(t.result->>'upstream_called', '') = 'true', (t.result->>'auto_requeued_at')::timestamptz` + taskFrom

func scanTask(row pgx.Row) (*TaskItem, error) {
	var (
		it                                TaskItem
		next, started, finished, cre, upd pgtype.Timestamptz
		noteAt, closedAt, requeuedAt      pgtype.Timestamptz
	)
	if err := row.Scan(&it.ID, &it.ServiceInstanceID, &it.InstanceName, &it.InstanceStatus, &it.ProductID, &it.ProductName,
		&it.TenantID, &it.TenantName, &it.OrderID, &it.Verb, &it.Status, &it.Stage, &it.Attempts, &it.MaxAttempts,
		&it.LastError, &next, &started, &finished, &it.ActorType, &it.ActorID, &it.Provisioner, &it.EndpointID, &cre, &upd,
		&it.Review.Note, &it.Review.NoteBy, &noteAt, &closedAt, &it.Review.ClosedBy, &it.Review.CloseReason,
		&it.SkippedWithChannel, &it.Trigger, &it.ChannelUnavailable, &it.UpstreamCalled, &requeuedAt); err != nil {
		return nil, err
	}
	it.NextRunAt, it.StartedAt, it.FinishedAt = fmtTime(next), fmtTime(started), fmtTime(finished)
	it.CreatedAt, it.UpdatedAt = fmtTime(cre), fmtTime(upd)
	it.Review.NoteAt, it.Review.ClosedAt = fmtTime(noteAt), fmtTime(closedAt)
	it.AutoRequeuedAt = fmtTime(requeuedAt)
	it.VerbLabel = VerbLabels[it.Verb]
	if it.VerbLabel == "" {
		it.VerbLabel = it.Verb
	}
	it.StageLabel = StageLabels[it.Stage]
	it.TriggerLabel = service_instance_service.TriggerLabels[it.Trigger]
	it.Retryable = it.Status == entity.TaskStatusFailed
	it.Closable = it.Stage == StageManual
	return &it, nil
}

// taskWhere 列表、计数共用的筛选条件（阶段与 skipped_with_channel 除外）。
func taskWhere(f TaskFilter) (string, []any) {
	where, args := []string{"TRUE"}, []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	if f.Verb != "" {
		where = append(where, "t.verb = "+arg(f.Verb))
	}
	if f.ServiceInstanceID > 0 {
		where = append(where, "t.service_instance_id = "+arg(f.ServiceInstanceID))
	}
	if f.TenantID > 0 {
		where = append(where, "t.tenant_id = "+arg(f.TenantID))
	}
	if f.OrderID > 0 {
		where = append(where, "t.order_id = "+arg(f.OrderID))
	}
	if f.Trigger != "" {
		where = append(where, "t.request->>'trigger' = "+arg(f.Trigger))
	}
	if f.ChannelUnavailable {
		where = append(where, channelUnavailableSQL)
	}
	return strings.Join(where, " AND "), args
}

// ManualByVerb 待人工的任务按动作分的条数（页签角标用）。动作筛选不参与（否则只剩一项），其他筛选照常生效。
func ManualByVerb(ctx context.Context, f TaskFilter) map[string]int64 {
	f.Verb = ""
	base, args := taskWhere(f)
	out := map[string]int64{}
	for v := range VerbLabels {
		out[v] = 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT t.verb, COUNT(*)`+taskFrom+` WHERE `+base+` AND `+stageSQL+` = 'manual' GROUP BY 1`, args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "delivery: 统计待人工任务失败: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			v string
			n int64
		)
		if rows.Scan(&v, &n) == nil {
			out[v] = n
		}
	}
	return out
}

// ListTasks 任务列表（新→旧）+ 各阶段计数（不受阶段筛选影响，给页签角标用；
// 另有一项 skipped_with_channel 是「有渠道却被跳过并自动激活」的条数）。
func ListTasks(ctx context.Context, f TaskFilter) ([]*TaskItem, int64, map[string]int64, *Fail) {
	base, args := taskWhere(f)
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	stats := map[string]int64{"skipped_with_channel": 0}
	for k := range StageLabels {
		stats[k] = 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+stageSQL+`, `+skippedSQL+`, COUNT(*)`+taskFrom+` WHERE `+base+` GROUP BY 1, 2`, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 统计开通任务失败: %v", err)
		return nil, 0, nil, fail(code.SystemError)
	}
	for rows.Next() {
		var (
			st      string
			skipped bool
			n       int64
		)
		if rows.Scan(&st, &skipped, &n) == nil {
			stats[st] += n
			if skipped {
				stats["skipped_with_channel"] += n
			}
		}
	}
	rows.Close()

	cond := base
	if f.Stage != "" && f.Stage != "all" {
		if _, ok := StageLabels[f.Stage]; !ok {
			return nil, 0, nil, fail(code.DeliveryInvalidRequest)
		}
		cond += " AND " + stageSQL + " = " + arg(f.Stage)
	}
	if f.SkippedWithChannel {
		cond += " AND " + skippedSQL
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*)`+taskFrom+` WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, nil, fail(code.SystemError)
	}
	page, limit := pageOf(f.Page, f.Limit)
	rows, err = globals.DB.Pool.Query(ctx, taskSelect+` WHERE `+cond+` ORDER BY t.id DESC LIMIT `+arg(limit)+` OFFSET `+arg((page-1)*limit), args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 列开通任务失败: %v", err)
		return nil, 0, nil, fail(code.SystemError)
	}
	defer rows.Close()
	list := []*TaskItem{}
	for rows.Next() {
		it, err := scanTask(rows)
		if err != nil {
			hlog.CtxErrorf(ctx, "delivery: 读开通任务失败: %v", err)
			return nil, 0, nil, fail(code.SystemError)
		}
		list = append(list, it)
	}
	rows.Close()
	fillTaskPlacements(ctx, list)
	return list, total, stats, nil
}

// GetTask 一条任务（含请求 / 结果，已脱敏）。
type TaskDetail struct {
	TaskItem
	Request any `json:"request"`
	Result  any `json:"result"`
}

// GetTask 任务详情。
func GetTask(ctx context.Context, id int64) (*TaskDetail, *Fail) {
	it, err := scanTask(globals.DB.Pool.QueryRow(ctx, taskSelect+` WHERE t.id = $1`, id))
	if err != nil {
		return nil, fail(code.ProvisionTaskNotFound)
	}
	fillTaskPlacements(ctx, []*TaskItem{it})
	d := &TaskDetail{TaskItem: *it}
	var req, res []byte
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(request, '{}'::jsonb), COALESCE(result, '{}'::jsonb) FROM provision_tasks WHERE id = $1`, id).Scan(&req, &res); err == nil {
		// 回显前再去一次密码类的键（落库时已保护过，这里是双保险，安全检查第 1 条）
		d.Request = service_instance_service.RedactSecrets(jsonAny(req))
		d.Result = service_instance_service.RedactSecrets(jsonAny(res))
	}
	return d, nil
}

// RetryTask 手动重试。重新打开已关闭的记录（关闭原因清掉，备注保留）。
func RetryTask(ctx context.Context, id, adminID int64) (*TaskDetail, *Fail) {
	if _, f := GetTask(ctx, id); f != nil {
		return nil, f
	}
	err := service_instance_service.RetryTaskByID(ctx, id, service_instance_service.TaskActor{Type: entity.ActorAdmin, ID: adminID})
	if errors.Is(err, service_instance_service.ErrTaskNotRetryable) {
		return nil, fail(code.ProvisionTaskNotRetryable)
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 重试任务 %d 失败: %v", id, err)
		return nil, fail(code.ProvisionTaskSaveFailed)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_task_reviews SET closed_at = NULL, closed_by = 0, close_reason = '', updated_at = NOW()
		 WHERE task_id = $1 AND closed_at IS NOT NULL`, id); err != nil {
		hlog.CtxWarnf(ctx, "delivery: 重开任务 %d 的关闭记录失败: %v", id, err)
	}
	return GetTask(ctx, id)
}

// NoteTask 写备注（覆盖上一条；任何阶段都能写）。
func NoteTask(ctx context.Context, id, adminID int64, note string) (*TaskDetail, *Fail) {
	if _, f := GetTask(ctx, id); f != nil {
		return nil, f
	}
	note = clip(note, 2000)
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO provision_task_reviews (task_id, note, note_by, note_at, created_at, updated_at)
		VALUES ($1, $2, $3, NOW(), NOW(), NOW())
		ON CONFLICT (task_id) DO UPDATE SET note = EXCLUDED.note, note_by = EXCLUDED.note_by, note_at = NOW(), updated_at = NOW()`,
		id, note, adminID); err != nil {
		hlog.CtxErrorf(ctx, "delivery: 保存任务 %d 备注失败: %v", id, err)
		return nil, fail(code.ProvisionTaskSaveFailed)
	}
	return GetTask(ctx, id)
}

// CloseTask 关闭一条待人工的任务（必须写原因）。关闭只是「有人处理过了」，不动任务本身。
func CloseTask(ctx context.Context, id, adminID int64, reason string) (*TaskDetail, *Fail) {
	reason = clip(reason, 500)
	if reason == "" {
		return nil, fail(code.ProvisionTaskReasonNeeded)
	}
	d, f := GetTask(ctx, id)
	if f != nil {
		return nil, f
	}
	if d.Stage != StageManual {
		return nil, fail(code.ProvisionTaskNotClosable)
	}
	// 条件写入：并发时以任务此刻仍是「重试用尽的失败」为准
	tag, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO provision_task_reviews AS r (task_id, closed_at, closed_by, close_reason, created_at, updated_at)
		SELECT t.id, NOW(), $2, $3, NOW(), NOW() FROM provision_tasks t
		 WHERE t.id = $1 AND t.status = 'failed' AND t.attempts >= t.max_attempts
		ON CONFLICT (task_id) DO UPDATE SET closed_at = NOW(), closed_by = EXCLUDED.closed_by,
		       close_reason = EXCLUDED.close_reason, updated_at = NOW()
		 WHERE r.closed_at IS NULL`, id, adminID, reason)
	if err != nil {
		hlog.CtxErrorf(ctx, "delivery: 关闭任务 %d 失败: %v", id, err)
		return nil, fail(code.ProvisionTaskSaveFailed)
	}
	if tag.RowsAffected() == 0 {
		return nil, fail(code.ProvisionTaskNotClosable)
	}
	// 关闭退订任务 = 管理员已在上游手工处理：清掉实例的退订失败标记、主机行复位，
	// 实例列表的「终止失败」筛选里不再出现，历史标记转任务也不会再转一次
	if d.Verb == entity.TaskVerbTerminate {
		service_instance_service.TerminateResolved(ctx, d.ServiceInstanceID)
	}
	return GetTask(ctx, id)
}

func jsonAny(raw []byte) any {
	var v any
	if err := sonicUnmarshal(raw, &v); err != nil {
		return map[string]any{}
	}
	return v
}
