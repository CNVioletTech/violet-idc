// Package platformkey_service 平台级只读 API Key 的后台管理：生成、改名 / 改范围 / 改限流、吊销、看调用日志。
//
// Key 不挂在任何租户下，只能调 scope 允许的只读汇总接口（见 middleware.PlatformKeyAuth）。
// secret 只在生成时返回一次；吊销不可恢复（要用就新建一把），这样日志里的 key_id 永远指向同一个对接方。
package platformkey_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// MaxRateLimit 后台能给单把 Key 配的每分钟上限。
const MaxRateLimit = 600

// Key 后台列表里的一把 Key（不含 secret）。
type Key struct {
	ID         int64    `json:"id"`
	KeyID      string   `json:"key_id"`
	Name       string   `json:"name"`
	Scopes     []string `json:"scopes"`
	RateLimit  int      `json:"rate_limit"`
	Status     int16    `json:"status"`
	LastUsedAt string   `json:"last_used_at"`
	RevokedAt  string   `json:"revoked_at"`
	CreatedAt  string   `json:"created_at"`
	Calls24h   int64    `json:"calls_24h"`
}

// Input 新建 / 修改。
type Input struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	RateLimit int      `json:"rate_limit"`
}

// Created 新建结果：secret 只在这里出现一次。
type Created struct {
	ID     int64  `json:"id"`
	KeyID  string `json:"key_id"`
	Secret string `json:"secret"`
}

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

func normalize(in *Input) int {
	in.Name = strings.TrimSpace(in.Name)
	if r := []rune(in.Name); len(r) > 64 {
		in.Name = string(r[:64])
	}
	if in.Name == "" {
		return code.ChannelSaveFailed
	}
	seen := map[string]bool{}
	scopes := make([]string, 0, len(in.Scopes))
	for _, s := range in.Scopes {
		s = strings.TrimSpace(s)
		if !middleware.ValidPlatformScope(s) {
			return code.PlatformKeyScopeInvalid
		}
		if !seen[s] {
			seen[s] = true
			scopes = append(scopes, s)
		}
	}
	if len(scopes) == 0 {
		return code.PlatformKeyScopeInvalid
	}
	in.Scopes = scopes
	if in.RateLimit < 0 {
		in.RateLimit = 0
	}
	if in.RateLimit > MaxRateLimit {
		in.RateLimit = MaxRateLimit
	}
	return code.ChannelSuccess
}

// Create 生成一把新 Key。
func Create(ctx context.Context, in Input, adminID int64) (*Created, int) {
	if ret := normalize(&in); ret != code.ChannelSuccess {
		return nil, ret
	}
	if !dbReady() {
		return nil, code.ChannelSaveFailed
	}
	scopes, _ := sonic.MarshalString(in.Scopes)
	out := &Created{KeyID: "pk_" + randomHex(12), Secret: randomHex(32)}
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO platform_api_keys (key_id, secret, name, scopes, rate_limit, created_by)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6) RETURNING id`,
		out.KeyID, out.Secret, in.Name, scopes, in.RateLimit, adminID).Scan(&out.ID)
	if err != nil {
		hlog.CtxErrorf(ctx, "platform key: 新建失败: %v", err)
		return nil, code.ChannelSaveFailed
	}
	return out, code.ChannelSuccess
}

// Update 改名称 / 范围 / 限流。已吊销的不能改。
func Update(ctx context.Context, id int64, in Input) int {
	if ret := normalize(&in); ret != code.ChannelSuccess {
		return ret
	}
	if !dbReady() {
		return code.ChannelSaveFailed
	}
	scopes, _ := sonic.MarshalString(in.Scopes)
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE platform_api_keys SET name = $2, scopes = $3::jsonb, rate_limit = $4, updated_at = NOW()
		 WHERE id = $1 AND status = 1`, id, in.Name, scopes, in.RateLimit)
	if err != nil {
		hlog.CtxErrorf(ctx, "platform key: 修改失败 id=%d: %v", id, err)
		return code.ChannelSaveFailed
	}
	if tag.RowsAffected() == 0 {
		return notFoundOrRevoked(ctx, id)
	}
	return code.ChannelSuccess
}

// Revoke 吊销：立即失效、不可恢复。
func Revoke(ctx context.Context, id int64) int {
	if !dbReady() {
		return code.ChannelSaveFailed
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE platform_api_keys SET status = 2, revoked_at = NOW(), updated_at = NOW()
		 WHERE id = $1 AND status = 1`, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "platform key: 吊销失败 id=%d: %v", id, err)
		return code.ChannelSaveFailed
	}
	if tag.RowsAffected() == 0 {
		return notFoundOrRevoked(ctx, id)
	}
	return code.ChannelSuccess
}

func notFoundOrRevoked(ctx context.Context, id int64) int {
	var exists bool
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform_api_keys WHERE id = $1)`, id).Scan(&exists)
	if exists {
		return code.PlatformKeyRevoked
	}
	return code.PlatformKeyNotFound
}

const tsFmt = `'YYYY-MM-DD"T"HH24:MI:SS"+08:00"'`

// List 全部 Key（含已吊销的，排在后面），附近 24 小时调用次数。
func List(ctx context.Context) ([]Key, error) {
	out := []Key{}
	if !dbReady() {
		return out, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT k.id, k.key_id, k.name, k.scopes::text, k.rate_limit, k.status,
		       COALESCE(to_char(k.last_used_at AT TIME ZONE 'Asia/Shanghai', `+tsFmt+`), ''),
		       COALESCE(to_char(k.revoked_at AT TIME ZONE 'Asia/Shanghai', `+tsFmt+`), ''),
		       to_char(k.created_at AT TIME ZONE 'Asia/Shanghai', `+tsFmt+`),
		       (SELECT COUNT(*) FROM platform_api_call_logs l
		         WHERE l.key_id = k.id AND l.created_at > NOW() - INTERVAL '24 hours')
		  FROM platform_api_keys k
		 ORDER BY k.status, k.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k Key
		var scopes string
		if err := rows.Scan(&k.ID, &k.KeyID, &k.Name, &scopes, &k.RateLimit, &k.Status,
			&k.LastUsedAt, &k.RevokedAt, &k.CreatedAt, &k.Calls24h); err != nil {
			return nil, err
		}
		_ = sonic.UnmarshalString(scopes, &k.Scopes)
		if k.Scopes == nil {
			k.Scopes = []string{}
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// CallLog 一条调用日志。
type CallLog struct {
	ID         int64  `json:"id"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	StatusCode int32  `json:"status_code"`
	Error      string `json:"error"`
	DurationMs int32  `json:"duration_ms"`
	ClientIP   string `json:"client_ip"`
	CreatedAt  string `json:"created_at"`
}

// Logs 某把 Key 的调用日志（新的在前）。
func Logs(ctx context.Context, id int64, page, limit int) ([]CallLog, int64, error) {
	out := []CallLog{}
	if !dbReady() {
		return out, 0, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	if page <= 0 {
		page = 1
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM platform_api_call_logs WHERE key_id = $1`, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, method, path, status_code, error, duration_ms, client_ip,
		       to_char(created_at AT TIME ZONE 'Asia/Shanghai', `+tsFmt+`)
		  FROM platform_api_call_logs WHERE key_id = $1
		 ORDER BY id DESC LIMIT $2 OFFSET $3`, id, limit, (page-1)*limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var l CallLog
		if err := rows.Scan(&l.ID, &l.Method, &l.Path, &l.StatusCode, &l.Error, &l.DurationMs,
			&l.ClientIP, &l.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
