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
