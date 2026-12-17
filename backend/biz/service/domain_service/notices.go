package domain_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 通知事件（后台「邮件模板 / 发送设置」能看到并配置；文案在 locales 的 notice.domain_* 键）。
const (
	EventRegistered    = "domain.registered"
	EventRenewed       = "domain.renewed"
	EventTransferred   = "domain.transferred"
	EventTaskFailed    = "domain.task_failed"
	EventExpiring      = "domain.expiring"
	EventExpired       = "domain.expired"
	EventAutoRenewFail = "domain.auto_renew_failed"
	EventContactReview = "domain.contact_reviewed"
	EventTaskSuspended = "domain.task_suspended" // 运营侧：上游余额不足等，需要管理员处理
)

func init() {
	notify_service.RegisterCategory(notify_service.CategoryDef{Key: "domain", Label: "域名"})
	v := func(pairs ...string) []notify_service.VarDef {
		out := make([]notify_service.VarDef, 0, len(pairs)/2)
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, notify_service.VarDef{Name: pairs[i], Label: pairs[i+1]})
		}
		return out
	}
	for _, e := range []notify_service.EventDef{
		{Key: EventRegistered, Label: "域名注册成功", Category: "domain", Vars: v("name", "域名", "expires_at", "到期时间")},
		{Key: EventRenewed, Label: "域名续费成功", Category: "domain", Vars: v("name", "域名", "expires_at", "新到期时间")},
		{Key: EventTransferred, Label: "域名转入成功", Category: "domain", Vars: v("name", "域名", "expires_at", "到期时间")},
		{Key: EventTaskFailed, Label: "域名操作失败", Category: "domain", Vars: v("name", "域名", "action", "操作", "reason", "原因", "refund", "退款说明")},
		{Key: EventExpiring, Label: "域名即将到期", Category: "domain", Vars: v("name", "域名", "days", "剩余天数", "expires_at", "到期时间")},
		{Key: EventExpired, Label: "域名已过期", Category: "domain", Vars: v("name", "域名", "expires_at", "到期时间")},
		{Key: EventAutoRenewFail, Label: "域名自动续费失败", Category: "domain", Vars: v("name", "域名", "amount", "续费金额", "reason", "原因")},
		{Key: EventContactReview, Label: "域名信息模板审核结果", Category: "domain", Vars: v("owner", "持有人", "registrar", "注册商", "result", "结果", "reason", "原因")},
		{Key: EventTaskSuspended, Label: "域名任务挂起（需处理）", Category: "admin", Ops: true, Vars: v("name", "域名", "action", "操作", "reason", "原因", "task_no", "任务号")},
	} {
		notify_service.RegisterEvent(e)
	}
}

var actionLabels = map[string]string{
	entity.DomainActionRegister:      "注册",
	entity.DomainActionRenew:         "续费",
	entity.DomainActionTransfer:      "转入",
	entity.DomainActionRedeem:        "赎回",
	entity.DomainActionNameServers:   "修改 DNS",
	entity.DomainActionChangeContact: "过户",
}

// ActionLabel 动作的中文名。
func ActionLabel(a string) string {
	if l, ok := actionLabels[a]; ok {
		return l
	}
	return a
}

// sendTenant 给租户发一条（站内信 + 已启用的邮件/短信渠道），不阻塞调用方。
func sendTenant(ctx context.Context, tenantID int64, event, key string, vars map[string]string) {
	if tenantID <= 0 || !dbReady() {
		return
	}
	c := bg(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("domain notify %s panic: %v", event, r)
			}
		}()
		cctx, cancel := context.WithTimeout(c, 30*time.Second)
		defer cancel()
		notify_service.Dispatch(cctx, notify_service.BuildNotice(cctx, tenantID, event, key, vars))
	}()
}

// sendOps 给运营发（钉钉/企微/Webhook + 后台配置的客服邮箱）。
func sendOps(ctx context.Context, event, key string, vars map[string]string) {
	if !dbReady() {
		return
	}
	c := bg(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("domain ops notify %s panic: %v", event, r)
			}
		}()
		cctx, cancel := context.WithTimeout(c, 30*time.Second)
		defer cancel()
		n := notify_service.BuildNotice(cctx, 0, event, key, vars)
		n.ToEmail = opsEmail(cctx)
		notify_service.Dispatch(cctx, n)
	}()
}

func dateOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func notifyContactReviewed(ctx context.Context, c *entity.DomainContact, registrarName, status, reason string) {
	result := "已通过"
	if status == entity.ContactRegRejected {
		result = "未通过"
	}
	if reason == "" {
		reason = "-"
	}
	sendTenant(ctx, c.TenantId, EventContactReview, "domain_contact_reviewed", map[string]string{
		"owner": c.Owner, "registrar": registrarTitle(registrarName), "result": result, "reason": reason,
	})
}

// opsEmail 官网「联系我们」里配的客服邮箱（site_configs.contact.email），运营类通知抄一份过去。
func opsEmail(ctx context.Context) string {
	var v string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'contact.email'`).Scan(&v); err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}
