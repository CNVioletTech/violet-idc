// Package risk_service 基础风控：黑名单（ip/email/phone）+ 同 IP 注册频控。
//
// 定位是"及格线"防薅：挡住已知恶意 IP/邮箱与脚本批量注册。
// 更复杂的设备指纹/行为模型不在本包范围。
package risk_service

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/contact_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// hitBlacklist 是否命中黑名单。ip 类型支持前缀段匹配（值以 . 或 : 结尾视为前缀，
// 如 "1.2.3." 命中 1.2.3.*），email/phone 精确匹配（大小写不敏感）。
func hitBlacklist(ctx context.Context, kind, value string) bool {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" || globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var n int
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM risk_blacklists
		WHERE kind = $1
		  AND ( lower(value) = $2
		        OR (kind = 'ip' AND (right(value,1) = '.' OR right(value,1) = ':')
		            AND left($2, length(value)) = lower(value)) )`,
		kind, value).Scan(&n)
	return err == nil && n > 0
}

// maxRegPerIPDay 同 IP 24h 注册上限（config 表 risk.max_reg_per_ip_day，0=关闭，默认 10）。
func maxRegPerIPDay(ctx context.Context) int {
	var v string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT value FROM config WHERE key = 'risk.max_reg_per_ip_day'`).Scan(&v); err == nil {
		if n, err2 := strconv.Atoi(strings.TrimSpace(v)); err2 == nil && n >= 0 {
			return n
		}
	}
	return 10
}

// CheckRegister 注册前置检查。通过返回 code.Success；否则返回风控错误码。
// 无论通过与否都会留一条 risk_events（拦截时带原因）。
func CheckRegister(ctx context.Context, ip, email, phone string) int {
	reason, ret := "", code.Success
	switch {
	case hitBlacklist(ctx, "ip", ip):
		reason, ret = "ip 命中黑名单", code.RiskBlacklisted
	case email != "" && hitBlacklist(ctx, "email", email):
		reason, ret = "邮箱命中黑名单", code.RiskBlacklisted
	case phone != "" && hitBlacklist(ctx, "phone", phone):
		reason, ret = "手机号命中黑名单", code.RiskBlacklisted
	default:
		if limit := maxRegPerIPDay(ctx); limit > 0 && ip != "" {
			var n int
			if err := globals.DB.Pool.QueryRow(ctx, `
				SELECT COUNT(*) FROM risk_events
				WHERE kind = 'register' AND ip = $1 AND blocked = false
				  AND created_at > NOW() - interval '24 hours'`, ip).Scan(&n); err == nil && n >= limit {
				reason, ret = "同 IP 24h 注册数超限", code.RiskTooManyRegistrations
			}
		}
	}
	recordEvent(ctx, "register", ip, 0, ret != code.Success, reason)
	if ret != code.Success {
		hlog.CtxWarnf(ctx, "risk: register blocked ip=%s: %s", ip, reason)
	}
	return ret
}

// CheckOrder 下单前置检查：来源 IP / 租户联系方式命中黑名单则拒绝。
// 资料里填的和团队主账号绑定的联系方式一并核对。
func CheckOrder(ctx context.Context, tenantID int64, ip string) int {
	if hitBlacklist(ctx, "ip", ip) {
		recordEvent(ctx, "order", ip, 0, true, "ip 命中黑名单")
		return code.RiskBlacklisted
	}
	if tenantID > 0 {
		c, _ := contact_service.Load(ctx, nil, tenantID)
		if hitBlacklist(ctx, "email", c.Email) || hitBlacklist(ctx, "email", c.AccountEmail) {
			recordEvent(ctx, "order", ip, 0, true, "租户邮箱命中黑名单")
			return code.RiskBlacklisted
		}
		// 手机号另外按归一化后的写法（去空格、横线）查一遍，和注册时比的是同一种写法
		for _, phone := range []string{c.Phone, contact_service.CanonPhone(c.Phone), c.AccountPhone, contact_service.CanonPhone(c.AccountPhone)} {
			if hitBlacklist(ctx, "phone", phone) {
				recordEvent(ctx, "order", ip, 0, true, "租户手机号命中黑名单")
				return code.RiskBlacklisted
			}
		}
	}
	return code.Success
}

// BindRegisteredUser 注册成功后把最近一条未拦截注册事件关联到用户（便于审计追踪）。
func BindRegisteredUser(ctx context.Context, ip string, userID int64) {
	if userID <= 0 {
		return
	}
	_, _ = globals.DB.Pool.Exec(ctx, `
		UPDATE risk_events SET user_id = $2
		WHERE id = (SELECT id FROM risk_events
		            WHERE kind = 'register' AND ip = $1 AND blocked = false AND user_id IS NULL
		            ORDER BY id DESC LIMIT 1)`, ip, userID)
}

// recordEvent 留痕（失败不影响主流程）。
func recordEvent(ctx context.Context, kind, ip string, userID int64, blocked bool, reason string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	var uid any
	if userID > 0 {
		uid = userID
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO risk_events (kind, ip, user_id, blocked, reason, created_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NOW())`,
		kind, ip, uid, blocked, reason); err != nil {
		hlog.CtxWarnf(ctx, "risk: record event failed: %v", err)
	}
}
