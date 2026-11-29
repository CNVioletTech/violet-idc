// Package tenant_audit 客户侧操作记录（tenant_audit_logs）的写入与查询。
//
// 访问密钥、实例过户这类不挂实例的租户级操作都记在这里；挂实例的运维动词
// 仍然记 instance_action_logs（见 service_instance_service.RecordAction）。
// 写入失败只记日志、不影响业务——与 RecordAction 同一取舍。
package tenant_audit

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// Entry 一条待写入的操作记录。
type Entry struct {
	TenantID    int64
	ActorType   string // user / admin / system
	ActorID     int64
	ActorName   string
	IP          string
	Category    string
	Action      string
	TargetID    int64
	TargetLabel string
	Detail      map[string]any
}

// Record 写一条操作记录（尽力而为）。
func Record(ctx context.Context, e Entry) {
	if globals.DB == nil || globals.DB.Pool == nil || e.TenantID <= 0 || e.Category == "" || e.Action == "" {
		return
	}
	if e.ActorType == "" {
		e.ActorType = "user"
	}
	raw := []byte("{}")
	if len(e.Detail) > 0 {
		if b, err := sonic.Marshal(e.Detail); err == nil {
			raw = b
		}
	}
	if _, err := globals.DB.Pool.Exec(context.WithoutCancel(ctx), `
		INSERT INTO tenant_audit_logs
		    (tenant_id, actor_type, actor_id, actor_name, ip, category, action, target_id, target_label, detail, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, NOW())`,
		e.TenantID, clip(e.ActorType, 16), e.ActorID, clip(e.ActorName, 128), clip(e.IP, 64),
		clip(e.Category, 32), clip(e.Action, 32), e.TargetID, clip(e.TargetLabel, 128), string(raw)); err != nil {
		hlog.CtxWarnf(ctx, "tenant audit: write %s.%s tenant=%d: %v", e.Category, e.Action, e.TenantID, err)
	}
}

// Query 查询条件。TenantID <= 0 表示不限租户（仅管理端用）。
type Query struct {
	TenantID int64
	Category string
	TargetID int64
	ActorID  int64 // > 0 时只看某个用户自己做的（受限子账号）
	Page     int
	Limit    int
}

// List 按时间倒序分页。
func List(ctx context.Context, q Query) ([]entity.TenantAuditLog, int64) {
	out := []entity.TenantAuditLog{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return out, 0
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 20
	}
	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if q.TenantID > 0 {
		add("tenant_id = ?", q.TenantID)
	}
	if q.Category != "" {
		add("category = ?", q.Category)
	}
	if q.TargetID > 0 {
		add("target_id = ?", q.TargetID)
	}
	if q.ActorID > 0 {
		add("actor_type = 'user' AND actor_id = ?", q.ActorID)
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_audit_logs WHERE `+cond, args...).Scan(&total); err != nil {
		hlog.CtxWarnf(ctx, "tenant audit: count: %v", err)
		return out, 0
	}
	args = append(args, q.Limit, (q.Page-1)*q.Limit)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, actor_type, actor_id, actor_name, ip, category, action, target_id, target_label, detail, created_at
		  FROM tenant_audit_logs WHERE `+cond+`
		 ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "tenant audit: list: %v", err)
		return out, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.TenantAuditLog])
	if err != nil {
		hlog.CtxWarnf(ctx, "tenant audit: scan: %v", err)
		return out, total
	}
	return list, total
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
