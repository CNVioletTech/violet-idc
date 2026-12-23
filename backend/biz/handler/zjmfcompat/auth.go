package zjmfcompat

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Login POST /zjmf/api/v1/auth  表单 username / password
//
// username = 代理商在本平台的登录名（用户名 / 邮箱 / 手机号），
// password = 该代理商在「代理商中心 → API 密钥」创建的密钥 secret（与 HMAC 开放 API 共用一把）。
// 成功：{"status":200,"data":{"jwt":"…"}}；失败：{"status":400,"msg":"api_account_or_password_error"}。
func Login(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	id, ok := authenticate(ctx, str(f, "username"), str(f, "password"))
	if !ok {
		fail(c, "api_account_or_password_error")
		return
	}
	tok, err := issueJWT(id)
	if err != nil {
		fail(c, "token_issue_failed")
		return
	}
	okMsg(c, "login_success", map[string]any{"jwt": tok})
}

// authenticate 用户名（用户名/邮箱/手机）+ API 密钥 secret → 身份；要求代理商已审核、密钥启用。
func authenticate(ctx context.Context, username, password string) (identity, bool) {
	var id identity
	if username == "" || password == "" || globals.DB == nil || globals.DB.Pool == nil {
		return id, false
	}
	// 用户名三种都认：登录名 / 邮箱 / 手机；也认 API 密钥的 Key ID（很多人会把 Key ID 当账号填）
	var ownerState int16
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT ak.id, ak.key_id, ak.tenant_id, u.id, u.username, u.status
		  FROM api_keys ak
		  JOIN tenants t ON t.id = ak.tenant_id AND t.deleted_at IS NULL
		  JOIN users u ON u.id = t.user_id AND u.deleted_at IS NULL
		  JOIN resellers r ON r.tenant_id = t.id AND r.status = 2
		 WHERE ak.status = 1 AND ak.secret = $2
		   AND (ak.key_id = $1 OR u.username = $1 OR (u.email <> '' AND u.email = $1) OR (u.phone <> '' AND u.phone = $1))
		 ORDER BY ak.id DESC LIMIT 1`, strings.TrimSpace(username), password).
		Scan(&id.APIKeyID, &id.KeyCode, &id.TenantID, &id.UserID, &id.Username, &ownerState)
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: auth failed for %q: %s（收到的密码 %d 位%s）", username, authFailureHint(ctx, strings.TrimSpace(username)),
			len(password), passwordShapeHint(password))
		return id, false
	}
	// 和网站登录同一把尺子：只拦管理员禁用 / 锁定的，状态是 0 的老账号照常放行
	if reason, blocked := middleware.BlockedLoginStatus(ownerState); blocked {
		hlog.CtxWarnf(ctx, "zjmfcompat: auth refused for %q: 账号已停用（%s）", username, reason)
		return identity{}, false
	}
	// 带权限范围 / 来源 IP 限制的访问密钥不能当魔方供货口令用：这条路拿不到逐请求的范围校验
	if middleware.ApiKeyRestricted(ctx, id.APIKeyID, id.KeyCode) {
		hlog.CtxWarnf(ctx, "zjmfcompat: key %s 带访问限制（只读或限来源 IP），不能用于魔方对接", id.KeyCode)
		return identity{}, false
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE api_keys SET last_used_at = NOW() WHERE id = $1`, id.APIKeyID)
	return id, true
}

// authFailureHint 登录失败时给运维看的原因（不回给对方，只进日志）。
func authFailureHint(ctx context.Context, username string) string {
	var uid, tid int64
	var rstatus, keys int
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT u.id, COALESCE(t.id, 0), COALESCE(r.status, 0),
		       (SELECT COUNT(*) FROM api_keys ak WHERE ak.tenant_id = t.id AND ak.status = 1)
		  FROM users u
		  LEFT JOIN tenants t ON t.user_id = u.id AND t.deleted_at IS NULL
		  LEFT JOIN resellers r ON r.tenant_id = t.id
		 WHERE u.deleted_at IS NULL AND (u.username = $1 OR (u.email <> '' AND u.email = $1) OR (u.phone <> '' AND u.phone = $1))
		 ORDER BY u.id LIMIT 1`, username).Scan(&uid, &tid, &rstatus, &keys)
	if err != nil {
		var n int
		if globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM api_keys WHERE key_id = $1`, username).Scan(&n) == nil {
			return "用户名是 Key ID，但 secret 不对或该密钥/代理商不可用"
		}
		return "没有这个用户名/邮箱/手机号/Key ID"
	}
	switch {
	case tid == 0:
		return "用户没有租户"
	case rstatus != 2:
		return "不是审核通过的代理商（resellers.status=" + strconv.Itoa(rstatus) + "）"
	case keys == 0:
		return "该代理商没有启用中的 API 密钥"
	}
	return "密钥 secret 不匹配"
}

// passwordShapeHint 不记录密码本身，只记录能帮助排查填错的形态特征。
func passwordShapeHint(pw string) string {
	var hints []string
	if strings.TrimSpace(pw) != pw {
		hints = append(hints, "首尾带空白")
	}
	if strings.ContainsAny(pw, " \t\r\n") {
		hints = append(hints, "中间有空白")
	}
	if len(pw) == 64 && strings.Trim(strings.ToLower(pw), "0123456789abcdef") == "" {
		hints = append(hints, "形如 secret")
	} else if strings.HasPrefix(pw, "ak_") || strings.HasPrefix(pw, middleware.ConsoleKeyPrefix) {
		hints = append(hints, "填的是 Key ID")
	} else if strings.Contains(pw, "PRIVATE KEY") {
		hints = append(hints, "填的是 RSA 私钥")
	}
	if len(hints) == 0 {
		return ""
	}
	return "，" + strings.Join(hints, "、")
}
