package accesskey_service

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/tenant_audit"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// AdminQuery 管理端密钥列表筛选。
type AdminQuery struct {
	TenantID int64
	Keyword  string // key_id / 备注 / 客户名称，模糊
	Status   int16  // 0 不限
	Source   string // console / reseller / ""
	Page     int
	Limit    int
}

// escapeLike 转义 LIKE / ILIKE 的通配符（配合 ESCAPE '\'）。
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// AdminList 全部客户的密钥。
func AdminList(ctx context.Context, q AdminQuery) ([]KeyView, int64) {
	out := []KeyView{}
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
		add("k.tenant_id = ?", q.TenantID)
	}
	if q.Status > 0 {
		add("k.status = ?", q.Status)
	}
	switch q.Source {
	case SourceConsole:
		where = append(where, "p.api_key_id IS NOT NULL")
	case SourceReseller:
		where = append(where, "p.api_key_id IS NULL")
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		add(`(k.key_id ILIKE ? ESCAPE '\' OR k.name ILIKE ? ESCAPE '\' OR t.name ILIKE ? ESCAPE '\')`, "%"+escapeLike(kw)+"%")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM api_keys k
		  LEFT JOIN api_key_policies p ON p.api_key_id = k.id
		  LEFT JOIN tenants t ON t.id = k.tenant_id
		 WHERE `+cond, args...).Scan(&total); err != nil {
		hlog.CtxWarnf(ctx, "access key admin: count: %v", err)
		return out, 0
	}
	args = append(args, q.Limit, (q.Page-1)*q.Limit)
	rows, err := globals.DB.Pool.Query(ctx, keySelect+` WHERE `+cond+
		` ORDER BY k.id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "access key admin: list: %v", err)
		return out, total
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanKey(rows)
		if err != nil {
			continue
		}
		v := r.view(nil)
		v.TenantId, v.TenantName = r.TenantId, r.TenantName
		out = append(out, v)
	}
	return out, total
}

// AdminSetEnabled 平台停用 / 恢复一把密钥。
//
// 平台停用的访问密钥在策略上记 disabled_by=admin，客户自己不能再启用；
// 代理商供货密钥没有策略行，只改状态（代理商中心本来就没有"启用"按钮）。
func AdminSetEnabled(ctx context.Context, a AdminActor, id int64, enable bool) (*KeyView, int) {
	var out *keyRow
	result := code.Success
	changed := false
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var tenantID int64
		if err := tx.QueryRow(ctx, `SELECT tenant_id FROM api_keys WHERE id = $1`, id).Scan(&tenantID); err != nil {
			result = code.AccessKeyNotFound
			return nil
		}
		r := loadKey(ctx, tx, tenantID, id)
		if r == nil {
			result = code.AccessKeyNotFound
			return nil
		}
		want, disabledBy := StatusDisabled, "admin"
		if enable {
			want, disabledBy = StatusEnabled, ""
		}
		if r.Status != want || (r.HasPolicy && r.DisabledBy != disabledBy) {
			changed = true
			if _, err := tx.Exec(ctx, `UPDATE api_keys SET status = $2, updated_at = NOW() WHERE id = $1`, id, want); err != nil {
				return err
			}
			if r.HasPolicy {
				if _, err := tx.Exec(ctx, `UPDATE api_key_policies SET disabled_by = $2, updated_at = NOW() WHERE api_key_id = $1`, id, disabledBy); err != nil {
					return err
				}
			}
		}
		out = loadKey(ctx, tx, tenantID, id)
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "access key admin: set status id=%d: %v", id, err)
		return nil, code.AccessKeySaveFailed
	}
	if result != code.Success {
		return nil, result
	}
	if out == nil {
		return nil, code.AccessKeySaveFailed
	}
	if changed {
		action := "admin_disable"
		if enable {
			action = "admin_enable"
		}
		tenant_audit.Record(ctx, tenant_audit.Entry{
			TenantID: out.TenantId, ActorType: "admin", ActorID: a.AdminID, ActorName: a.Name, IP: a.IP,
			Category: entity.AuditCategoryAccessKey, Action: action, TargetID: out.Id, TargetLabel: out.KeyId,
		})
	}
	v := out.view(nil)
	v.TenantId, v.TenantName = out.TenantId, out.TenantName
	return &v, code.Success
}

// AdminLogs 管理端看密钥操作记录（可按租户、按密钥筛）。
func AdminLogs(ctx context.Context, tenantID, keyID int64, page, limit int) ([]entity.TenantAuditLog, int64) {
	return tenant_audit.List(ctx, tenant_audit.Query{
		TenantID: tenantID, TargetID: keyID, Category: entity.AuditCategoryAccessKey, Page: page, Limit: limit,
	})
}

// Settings 后台可调的设置。
type Settings struct {
	MaxPerTenant int `json:"max_per_tenant"`
	// DownstreamConsoleURL 下游控制台域名（#127）。保存时不带这个字段 = 不动它（老版本的后台页面不会传）。
	DownstreamConsoleURL *string `json:"downstream_console_url"`
}

// GetSettings 读设置。
func GetSettings(ctx context.Context) Settings {
	base := DownstreamConsoleBase(ctx)
	return Settings{MaxPerTenant: MaxPerTenant(ctx), DownstreamConsoleURL: &base}
}

// SaveSettings 写设置（config 表）。
func SaveSettings(ctx context.Context, s Settings) int {
	if s.MaxPerTenant < 1 || s.MaxPerTenant > maxMaxPerTenant {
		return code.AccessKeySettingsInvalid
	}
	if s.DownstreamConsoleURL != nil {
		if _, ret := SaveDownstreamConsole(ctx, *s.DownstreamConsoleURL); ret != code.Success {
			return ret
		}
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
		VALUES ($1, $2, '每个客户最多能建几把访问密钥（含代理商供货密钥），1-1000', '访问密钥上限/客户', false, '开放接口', 'text', 0)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, deleted_at = NULL, updated_at = NOW()`,
		SettingMaxPerTenant, strconv.Itoa(s.MaxPerTenant)); err != nil {
		hlog.CtxErrorf(ctx, "access key: save settings: %v", err)
		return code.AccessKeySaveFailed
	}
	return code.Success
}
