package accesskey_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/tenant_audit"
	"Printf/backend_template/internal/configrows"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 配置键（config 表，后台「系统配置」页可改；本包 init 时登记出厂行）。
const (
	SettingMaxPerTenant = "access_key.max_per_tenant"
	defaultMaxPerTenant = 20
	maxMaxPerTenant     = 1000
	maxRemarkRunes      = 64
)

// 密钥来源
const (
	SourceConsole  = "console"  // 控制台「访问密钥」页创建，有策略行
	SourceReseller = "reseller" // 代理商中心创建的供货密钥，无策略行
)

// 密钥状态（api_keys.status）
const (
	StatusEnabled  int16 = 1
	StatusDisabled int16 = 2
)

func init() {
	configrows.Rows = append(configrows.Rows, configrows.Row{
		Key: SettingMaxPerTenant, Value: strconv.Itoa(defaultMaxPerTenant),
		Title: "访问密钥上限/客户", Desc: "每个客户最多能建几把访问密钥（含代理商供货密钥），1-1000", Group: "开放接口",
	})
}

// Actor 客户侧操作人（从请求上下文取，见 handler）。
type Actor struct {
	TenantID int64
	UserID   int64
	Role     string // owner / admin / finance / readonly
	Name     string
	IP       string
}

func (a Actor) manager() bool { return middleware.TenantRoleIsManager(a.Role) }

// AdminActor 管理端操作人。
type AdminActor struct {
	AdminID int64
	Name    string
	IP      string
}

// Creator 创建人。
type Creator struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
}

// KeyView 列表 / 详情返回给前端的一把密钥（不含 secret）。
type KeyView struct {
	Id          int64    `json:"id"`
	KeyId       string   `json:"key_id"`
	Remark      string   `json:"remark"`
	Source      string   `json:"source"`
	Scopes      []string `json:"scopes"`
	IpWhitelist []string `json:"ip_whitelist"`
	Status      int16    `json:"status"`
	DisabledBy  string   `json:"disabled_by"`
	LastUsedAt  string   `json:"last_used_at"`
	CreatedAt   string   `json:"created_at"`
	CreatedBy   Creator  `json:"created_by"`
	// Editable 当前操作人能不能改这把密钥（前端据此置灰按钮）
	Editable bool `json:"editable"`
	// 以下仅管理端列表填
	TenantId   int64  `json:"tenant_id,omitempty"`
	TenantName string `json:"tenant_name,omitempty"`
}

// SecretView 创建 / 重置时返回：secret 只在这里出现一次。
type SecretView struct {
	KeyView
	Secret string `json:"secret"`
}

// ListMeta 列表附带的元信息。
type ListMeta struct {
	Limit           int         `json:"limit"`
	Used            int         `json:"used"`
	GrantableScopes []string    `json:"grantable_scopes"`
	Scopes          []ScopeItem `json:"scopes"`
}

// ScopeItem 一个权限范围枚举项。
type ScopeItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// ScopeItems 权限范围枚举（固定顺序）。
func ScopeItems() []ScopeItem {
	out := make([]ScopeItem, 0, len(AllScopes))
	for _, s := range AllScopes {
		out = append(out, ScopeItem{Key: s, Label: ScopeLabels[s]})
	}
	return out
}

// keyRow 一把密钥 + 策略。
type keyRow struct {
	Id            int64
	TenantId      int64
	KeyId         string
	Name          string
	Status        int16
	LastUsedAt    *time.Time
	CreatedAt     time.Time
	HasPolicy     bool
	Scopes        []string
	IPs           []string
	CreatedBy     int64
	CreatedByName string
	DisabledBy    string
	TenantName    string
}

const keySelect = `
	SELECT k.id, k.tenant_id, k.key_id, k.name, k.status, k.last_used_at, k.created_at,
	       p.api_key_id IS NOT NULL, COALESCE(p.scopes, '[]'::jsonb)::text, COALESCE(p.ip_whitelist, '[]'::jsonb)::text,
	       COALESCE(p.created_by, 0), COALESCE(p.created_by_name, ''), COALESCE(p.disabled_by, ''),
	       COALESCE(t.name, '')
	  FROM api_keys k
	  LEFT JOIN api_key_policies p ON p.api_key_id = k.id
	  LEFT JOIN tenants t ON t.id = k.tenant_id`

func scanKey(row pgx.Row) (*keyRow, error) {
	var r keyRow
	var scopes, ips string
	if err := row.Scan(&r.Id, &r.TenantId, &r.KeyId, &r.Name, &r.Status, &r.LastUsedAt, &r.CreatedAt,
		&r.HasPolicy, &scopes, &ips, &r.CreatedBy, &r.CreatedByName, &r.DisabledBy, &r.TenantName); err != nil {
		return nil, err
	}
	r.Scopes = parseStrings(scopes)
	r.IPs = parseStrings(ips)
	if !r.HasPolicy {
		// 代理商供货密钥：原口径全部权限、不限来源
		r.Scopes = append([]string{}, AllScopes...)
	}
	return &r, nil
}

func parseStrings(raw string) []string {
	out := []string{}
	if raw == "" {
		return out
	}
	_ = sonic.UnmarshalString(raw, &out)
	return out
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func (r *keyRow) view(a *Actor) KeyView {
	v := KeyView{
		Id: r.Id, KeyId: r.KeyId, Remark: r.Name, Source: SourceConsole,
		Scopes: r.Scopes, IpWhitelist: r.IPs, Status: r.Status, DisabledBy: r.DisabledBy,
		CreatedAt: fmtTime(r.CreatedAt), CreatedBy: Creator{Id: r.CreatedBy, Name: r.CreatedByName},
	}
	if r.LastUsedAt != nil {
		v.LastUsedAt = fmtTime(*r.LastUsedAt)
	}
	if !r.HasPolicy {
		v.Source = SourceReseller
	}
	if a != nil {
		v.Editable = r.HasPolicy && (a.manager() || r.CreatedBy == a.UserID)
	}
	return v
}

// loadKey 取本租户的一把密钥；不存在或不属于该租户返回 nil。
func loadKey(ctx context.Context, q pgx.Tx, tenantID, id int64) *keyRow {
	sql := keySelect + ` WHERE k.id = $1 AND k.tenant_id = $2`
	var row pgx.Row
	if q != nil {
		row = q.QueryRow(ctx, sql+` FOR UPDATE OF k`, id, tenantID)
	} else {
		row = globals.DB.Pool.QueryRow(ctx, sql, id, tenantID)
	}
	r, err := scanKey(row)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			hlog.CtxWarnf(ctx, "access key: load id=%d tenant=%d: %v", id, tenantID, err)
		}
		return nil
	}
	return r
}

// MaxPerTenant 每个客户的密钥上限（config 表 access_key.max_per_tenant，缺省 20）。
func MaxPerTenant(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return defaultMaxPerTenant
	}
	v := strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, SettingMaxPerTenant))
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxMaxPerTenant {
		return defaultMaxPerTenant
	}
	return n
}

// ==================== 客户侧 ====================

// List 本租户的密钥。所有者 / 管理员看全部；受限子账号只看自己建的。
func List(ctx context.Context, a Actor) ([]KeyView, ListMeta, int) {
	meta := ListMeta{Limit: MaxPerTenant(ctx), Scopes: ScopeItems(), GrantableScopes: []string{}}
	for _, s := range AllScopes {
		if RoleScopes(a.Role)[s] {
			meta.GrantableScopes = append(meta.GrantableScopes, s)
		}
	}
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, meta, code.AccessKeyIdentityMissing
	}
	out := []KeyView{}
	rows, err := globals.DB.Pool.Query(ctx, keySelect+` WHERE k.tenant_id = $1 ORDER BY k.id DESC`, a.TenantID)
	if err != nil {
		hlog.CtxWarnf(ctx, "access key: list tenant=%d: %v", a.TenantID, err)
		return out, meta, code.Success
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanKey(rows)
		if err != nil {
			continue
		}
		meta.Used++
		if !a.manager() && (!r.HasPolicy || r.CreatedBy != a.UserID) {
			continue
		}
		out = append(out, r.view(&a))
	}
	return out, meta, code.Success
}

// CreateReq 创建请求。
type CreateReq struct {
	Remark      string   `json:"remark"`
	Scopes      []string `json:"scopes"`
	IpWhitelist []string `json:"ip_whitelist"`
}

// UpdateReq 修改请求；字段为 nil 表示不改。
type UpdateReq struct {
	Remark      *string   `json:"remark"`
	Scopes      *[]string `json:"scopes"`
	IpWhitelist *[]string `json:"ip_whitelist"`
}

func validateRemark(s string) (string, int) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxRemarkRunes {
		return "", code.AccessKeyRemarkTooLong
	}
	return s, code.Success
}

func validateIPs(in []string) ([]string, int) {
	if len(in) > MaxIPEntries {
		return nil, code.AccessKeyIPListTooLong
	}
	ips, ok := NormalizeIPList(in)
	if !ok {
		return nil, code.AccessKeyIPInvalid
	}
	return ips, code.Success
}

// validateScopes 规范化并校验不超过 role 允许的范围。
func validateScopes(in []string, roles ...string) ([]string, int) {
	scopes, ok := NormalizeScopes(in)
	if !ok {
		return nil, code.AccessKeyScopeInvalid
	}
	for _, role := range roles {
		allowed := RoleScopes(role)
		for _, s := range scopes {
			if !allowed[s] {
				return nil, code.AccessKeyScopeExceedsRole
			}
		}
	}
	return scopes, code.Success
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func newKeyPair() (keyID, secret string) {
	return middleware.ConsoleKeyPrefix + randomHex(12), randomHex(32)
}

func mustJSON(v any) string {
	b, err := sonic.MarshalString(v)
	if err != nil {
		return "[]"
	}
	return b
}

func (a Actor) audit(ctx context.Context, action string, r *keyRow, detail map[string]any) {
	tenant_audit.Record(ctx, tenant_audit.Entry{
		TenantID: a.TenantID, ActorType: "user", ActorID: a.UserID, ActorName: a.Name, IP: a.IP,
		Category: entity.AuditCategoryAccessKey, Action: action, TargetID: r.Id, TargetLabel: r.KeyId, Detail: detail,
	})
}

// Create 新建一把访问密钥。secret 只在返回值里出现这一次。
func Create(ctx context.Context, a Actor, req CreateReq) (*SecretView, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.AccessKeyIdentityMissing
	}
	remark, ret := validateRemark(req.Remark)
	if ret != code.Success {
		return nil, ret
	}
	scopes, ret := validateScopes(req.Scopes, a.Role)
	if ret != code.Success {
		return nil, ret
	}
	ips, ret := validateIPs(req.IpWhitelist)
	if ret != code.Success {
		return nil, ret
	}
	limit := MaxPerTenant(ctx)
	keyID, secret := newKeyPair()
	var created *keyRow
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		// 同一租户并发创建串行化，否则两个请求同时读到 19 会一起建成 21 把
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(72600, $1::int)`, int32(a.TenantID&0x7fffffff)); err != nil {
			return err
		}
		var used int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM api_keys WHERE tenant_id = $1`, a.TenantID).Scan(&used); err != nil {
			return err
		}
		if used >= limit {
			result = code.AccessKeyLimitReached
			return nil
		}
		var id int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO api_keys (tenant_id, key_id, secret, name, status) VALUES ($1, $2, $3, $4, 1) RETURNING id`,
			a.TenantID, keyID, secret, remark).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO api_key_policies (api_key_id, tenant_id, scopes, ip_whitelist, created_by, created_by_name, created_at, updated_at)
			VALUES ($1, $2, $3::jsonb, $4::jsonb, $5, $6, NOW(), NOW())`,
			id, a.TenantID, mustJSON(scopes), mustJSON(ips), a.UserID, clipName(a.Name)); err != nil {
			return err
		}
		created = loadKey(ctx, tx, a.TenantID, id)
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "access key: create tenant=%d: %v", a.TenantID, err)
		return nil, code.AccessKeySaveFailed
	}
	if result != code.Success {
		return nil, result
	}
	if created == nil {
		return nil, code.AccessKeySaveFailed
	}
	a.audit(ctx, "create", created, map[string]any{"remark": remark, "scopes": scopes, "ip_whitelist": ips})
	return &SecretView{KeyView: created.view(&a), Secret: secret}, code.Success
}

func clipName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 128 {
		return string(r[:128])
	}
	return s
}

// mutable 取一把当前操作人能改的密钥。
func mutable(ctx context.Context, tx pgx.Tx, a Actor, id int64) (*keyRow, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.AccessKeyIdentityMissing
	}
	r := loadKey(ctx, tx, a.TenantID, id)
	if r == nil {
		return nil, code.AccessKeyNotFound
	}
	if !r.HasPolicy {
		// 受限子账号连看都看不到代理商密钥，回"不存在"而不是"去代理商中心"
		if !a.manager() {
			return nil, code.AccessKeyNotFound
		}
		return nil, code.AccessKeyResellerKeyLocked
	}
	if !a.manager() && r.CreatedBy != a.UserID {
		// 别人的密钥：受限子账号在列表里看不到，这里同样回"不存在"
		return nil, code.AccessKeyNotFound
	}
	return r, code.Success
}

// creatorRole 创建人当前在该租户里的角色；已不在租户里返回 ""。
func creatorRole(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, tenantID, userID int64) string {
	var role string
	err := q.QueryRow(ctx, `
		SELECT CASE WHEN t.user_id = $2 THEN 'owner' ELSE COALESCE(m.role, '') END
		  FROM tenants t
		  LEFT JOIN tenant_members m ON m.user_id = $2 AND m.tenant_id = t.id
		 WHERE t.id = $1 AND t.deleted_at IS NULL`, tenantID, userID).Scan(&role)
	if err != nil {
		return ""
	}
	return role
}

// Update 改备注 / 权限范围 / 来源 IP。
func Update(ctx context.Context, a Actor, id int64, req UpdateReq) (*KeyView, int) {
	var updated *keyRow
	result := code.Success
	var detail map[string]any
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		r, ret := mutable(ctx, tx, a, id)
		if ret != code.Success {
			result = ret
			return nil
		}
		detail = map[string]any{}
		remark := r.Name
		if req.Remark != nil {
			if remark, ret = validateRemark(*req.Remark); ret != code.Success {
				result = ret
				return nil
			}
			if remark != r.Name {
				detail["remark"] = remark
			}
		}
		scopes := r.Scopes
		if req.Scopes != nil {
			// 既不能超过操作人自己，也不能超过创建人（否则运行时也会被创建人角色截掉，改了等于白改）
			roles := []string{a.Role}
			if cr := creatorRole(ctx, tx, a.TenantID, r.CreatedBy); cr != "" {
				roles = append(roles, cr)
			}
			if scopes, ret = validateScopes(*req.Scopes, roles...); ret != code.Success {
				result = ret
				return nil
			}
			if mustJSON(scopes) != mustJSON(r.Scopes) {
				detail["scopes"] = scopes
			}
		}
		ips := r.IPs
		if req.IpWhitelist != nil {
			if ips, ret = validateIPs(*req.IpWhitelist); ret != code.Success {
				result = ret
				return nil
			}
			if mustJSON(ips) != mustJSON(r.IPs) {
				detail["ip_whitelist"] = ips
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET name = $2, updated_at = NOW() WHERE id = $1`, r.Id, remark); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE api_key_policies SET scopes = $2::jsonb, ip_whitelist = $3::jsonb, updated_at = NOW()
			 WHERE api_key_id = $1`, r.Id, mustJSON(scopes), mustJSON(ips)); err != nil {
			return err
		}
		updated = loadKey(ctx, tx, a.TenantID, r.Id)
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "access key: update id=%d: %v", id, err)
		return nil, code.AccessKeySaveFailed
	}
	if result != code.Success {
		return nil, result
	}
	if updated == nil {
		return nil, code.AccessKeySaveFailed
	}
	if len(detail) > 0 {
		a.audit(ctx, "update", updated, detail)
	}
	v := updated.view(&a)
	return &v, code.Success
}

// SetEnabled 启用 / 停用。幂等：已是目标状态直接成功、不记操作记录。
func SetEnabled(ctx context.Context, a Actor, id int64, enable bool) (*KeyView, int) {
	var out *keyRow
	result := code.Success
	changed := false
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		r, ret := mutable(ctx, tx, a, id)
		if ret != code.Success {
			result = ret
			return nil
		}
		want := StatusDisabled
		disabledBy := "user"
		if enable {
			want, disabledBy = StatusEnabled, ""
			// 平台停用的密钥（风控 / 投诉）客户不能自己再打开
			if r.DisabledBy == "admin" {
				result = code.AccessKeyDisabledByAdmin
				return nil
			}
		}
		if r.Status != want {
			changed = true
			if _, err := tx.Exec(ctx, `UPDATE api_keys SET status = $2, updated_at = NOW() WHERE id = $1`, r.Id, want); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE api_key_policies SET disabled_by = $2, updated_at = NOW() WHERE api_key_id = $1`, r.Id, disabledBy); err != nil {
				return err
			}
		}
		out = loadKey(ctx, tx, a.TenantID, r.Id)
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "access key: set status id=%d: %v", id, err)
		return nil, code.AccessKeySaveFailed
	}
	if result != code.Success {
		return nil, result
	}
	if out == nil {
		return nil, code.AccessKeySaveFailed
	}
	if changed {
		action := "disable"
		if enable {
			action = "enable"
		}
		a.audit(ctx, action, out, nil)
	}
	v := out.view(&a)
	return &v, code.Success
}

// ResetSecret 重置 secret：旧的立即失效，新的只返回这一次。
func ResetSecret(ctx context.Context, a Actor, id int64) (*SecretView, int) {
	secret := randomHex(32)
	var out *keyRow
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		r, ret := mutable(ctx, tx, a, id)
		if ret != code.Success {
			result = ret
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET secret = $2, updated_at = NOW() WHERE id = $1`, r.Id, secret); err != nil {
			return err
		}
		out = loadKey(ctx, tx, a.TenantID, r.Id)
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "access key: reset secret id=%d: %v", id, err)
		return nil, code.AccessKeySaveFailed
	}
	if result != code.Success {
		return nil, result
	}
	if out == nil {
		return nil, code.AccessKeySaveFailed
	}
	a.audit(ctx, "reset_secret", out, nil)
	return &SecretView{KeyView: out.view(&a), Secret: secret}, code.Success
}

// Delete 删除密钥（不可恢复）。
func Delete(ctx context.Context, a Actor, id int64) int {
	var gone *keyRow
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		r, ret := mutable(ctx, tx, a, id)
		if ret != code.Success {
			result = ret
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM api_key_policies WHERE api_key_id = $1`, r.Id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM api_keys WHERE id = $1 AND tenant_id = $2`, r.Id, a.TenantID); err != nil {
			return err
		}
		gone = r
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "access key: delete id=%d: %v", id, err)
		return code.AccessKeySaveFailed
	}
	if result != code.Success {
		return result
	}
	a.audit(ctx, "delete", gone, map[string]any{"remark": gone.Name})
	return code.Success
}

// Logs 本租户的密钥操作记录。受限子账号只看自己做的。
func Logs(ctx context.Context, a Actor, page, limit int) ([]entity.TenantAuditLog, int64, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, 0, code.AccessKeyIdentityMissing
	}
	q := tenant_audit.Query{TenantID: a.TenantID, Category: entity.AuditCategoryAccessKey, Page: page, Limit: limit}
	if !a.manager() {
		q.ActorID = a.UserID
	}
	list, total := tenant_audit.List(ctx, q)
	return list, total, code.Success
}
