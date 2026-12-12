package service_instance_service

// 实例操作日志（instance_action_logs）。
//
// 谁在什么时候对这台机器做了什么、结果如何。管理端所有实例动词（含看密码、
// 改到期时间）与用户端全部 vmops 动词都经这里留痕；写入失败只记日志不影响业务。

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// LogActor 操作人。
type LogActor struct {
	Type string // admin / user / system / openapi
	ID   int64
	Name string
	IP   string
}

// RecordAction 落一条操作日志。params 里的凭据字段会被脱敏（键名含 pass/secret/token/key/pwd）。
func RecordAction(ctx context.Context, siID, tenantID int64, actor LogActor, action string, params map[string]any, ok bool, errMsg string, duration time.Duration, taskID int64) {
	if globals.DB == nil || globals.DB.Pool == nil || siID <= 0 || action == "" {
		return
	}
	if actor.Type == "" {
		actor.Type = entity.ActorSystem
	}
	result := "ok"
	if !ok {
		result = "fail"
	}
	raw, _ := sonic.Marshal(redactParams(params, 0))
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	bg := context.WithoutCancel(ctx)
	if _, err := globals.DB.Pool.Exec(bg, `
		INSERT INTO instance_action_logs
		    (service_instance_id, tenant_id, actor_type, actor_id, actor_name, ip, action, params, result, error, duration_ms, task_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12, NOW())`,
		siID, tenantID, actor.Type, actor.ID, truncateStr(actor.Name, 128), truncateStr(actor.IP, 64),
		truncateStr(action, 64), string(raw), result, truncateErr(errMsg), int(duration.Milliseconds()), taskID); err != nil {
		hlog.CtxWarnf(ctx, "action log: write si=%d action=%s: %v", siID, action, err)
	}
}

// redactParams 递归把凭据类键的值替换为 "***"。
func redactParams(m map[string]any, depth int) map[string]any {
	if len(m) == 0 || depth > maxAccessDepth {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if nested, ok := v.(map[string]any); ok {
			out[k] = redactParams(nested, depth+1)
			continue
		}
		if isPasswordKey(k) {
			if s, ok := v.(string); ok && s != "" {
				out[k] = "***"
				continue
			}
		}
		out[k] = v
	}
	return out
}

func truncateStr(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ListActionLogs 实例的操作日志（新→旧）。
func ListActionLogs(ctx context.Context, siID int64, page, limit int) ([]entity.InstanceActionLog, int64) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1`, siID).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT * FROM instance_action_logs WHERE service_instance_id = $1
		 ORDER BY id DESC LIMIT $2 OFFSET $3`, siID, limit, (page-1)*limit)
	if err != nil {
		return nil, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.InstanceActionLog])
	if err != nil {
		return nil, total
	}
	return list, total
}

// ClientActionLog 用户端看到的一条实例操作记录（白名单字段）。
//
// 字段按客户端控制台实际用到的挑：新控制台实例详情的「操作记录」（id / created_at / action / result / error /
// actor_name / ip），经典版控制台的日志页签（再加 actor_type / actor_id / duration_ms）。
// 不给 params（后台改配的 reason、手改主机信息的上游编号等只做审计用）、tenant_id、task_id。
// 唯一的例外是救援那几行（action=rescue）：只给 params.action（enter / exit），前端据此写「进入 / 退出救援系统」，
// 别的参数一个都不给（见 clientLogParams）。
type ClientActionLog struct {
	Id         int64          `json:"id"`
	ActorType  string         `json:"actor_type"`
	ActorId    int64          `json:"actor_id"`
	ActorName  string         `json:"actor_name"`
	Ip         string         `json:"ip"`
	Action     string         `json:"action"`
	Result     string         `json:"result"`
	Error      string         `json:"error"`
	DurationMs int            `json:"duration_ms"`
	CreatedAt  types.JsonTime `json:"created_at"`
	// Params 只有救援那几行有，且只有 {"action": "enter"|"exit"}；其余行不出（2.6.1 #110）
	Params map[string]any `json:"params,omitempty"`
}

// clientLogParams 客户端操作记录里给哪些参数：白名单，只有救援行的 action（enter / exit 两个值），其余一律 nil。
// 日志参数是请求体（救援请求体只有 action；临时密码在响应里，不进日志），但不信任它——别的键、别的值都不放。
func clientLogParams(action string, params any) map[string]any {
	if action != "rescue" {
		return nil
	}
	m, _ := params.(map[string]any)
	switch v, _ := m["action"].(string); v {
	case "enter", "exit":
		return map[string]any{"action": v}
	}
	return nil
}

// AdminActorLabel 客户看到的管理员操作人：客户看得到「平台做过什么」，看不到是哪位员工、从哪个 IP 做的。
const AdminActorLabel = "平台管理员"

// ClientErrorText 客户看得到的失败原因。
//   - 管理员的操作：记下来的是管理端回包的 message（业务文案 +「：」+ 渠道原话，管理端不清洗，里面有上游地址、内网 IP），
//     只留「：」前面的业务文案；
//   - 其它（客户自己、访问密钥、系统、上游回调）：去掉地址和 IP。客户自己的操作记下来的本来就是清洗过的回包，这里只是兜底。
func ClientErrorText(actorType, errText string) string {
	t := strings.TrimSpace(errText)
	if t == "" {
		return ""
	}
	if actorType == entity.ActorAdmin {
		if i := strings.Index(t, "："); i > 0 {
			t = t[:i]
		}
	}
	return scrubChannelText(t)
}

// ListClientActionLogs 用户端实例操作记录（新→旧）。
//
// 只列这台实例在**当前主人**（tenantID）名下的记录：实例过户以后（过户只改 service_instances.tenant_id），
// 原主人那段的操作、用户名和来源 IP 新主人看不到。字段只给白名单（见 ClientActionLog），
// 管理员的操作只写「平台管理员」、不给来源 IP，失败原因见 ClientErrorText。
func ListClientActionLogs(ctx context.Context, siID, tenantID int64, page, limit int) ([]ClientActionLog, int64) {
	out := []ClientActionLog{}
	if siID <= 0 || tenantID <= 0 {
		return out, 0
	}
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs WHERE service_instance_id = $1 AND tenant_id = $2`,
		siID, tenantID).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT * FROM instance_action_logs WHERE service_instance_id = $1 AND tenant_id = $2
		 ORDER BY id DESC LIMIT $3 OFFSET $4`, siID, tenantID, limit, (page-1)*limit)
	if err != nil {
		return out, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.InstanceActionLog])
	if err != nil {
		return out, total
	}
	for i := range list {
		l := &list[i]
		it := ClientActionLog{
			Id: l.Id, ActorType: l.ActorType, ActorId: l.ActorId, ActorName: l.ActorName, Ip: l.Ip,
			Action: l.Action, Result: l.Result, Error: ClientErrorText(l.ActorType, l.Error),
			DurationMs: l.DurationMs, CreatedAt: l.CreatedAt, Params: clientLogParams(l.Action, l.Params),
		}
		switch l.ActorType {
		case entity.ActorAdmin:
			it.ActorId, it.ActorName, it.Ip = 0, AdminActorLabel, ""
		case entity.ActorSystem:
			it.Ip = ""
		}
		out = append(out, it)
	}
	return out, total
}
