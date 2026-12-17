package mail_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 通知事件（后台「邮件模板 / 发送设置」能看到并配置；站内信与默认邮件正文走 locales 的 notice.mail_* 键，
// 出厂邮件模板在下面 RegisterSeedTemplate 里种）。
const (
	EventOpened         = "mail.opened"
	EventRenewed        = "mail.renewed"
	EventUpdated        = "mail.updated" // 加用户 / 升级版本 / 换绑域名成功
	EventTaskFailed     = "mail.task_failed"
	EventDomainRejected = "mail.domain_rejected" // 开通时域名不能用，邮箱退回待绑定
	EventExpiring       = "mail.expiring"
	EventExpired        = "mail.expired"
	EventAutoRenewFail  = "mail.auto_renew_failed"
	EventTaskSuspended  = "mail.task_suspended" // 运营侧：上游余额不足等，需要管理员处理
)

func init() {
	notify_service.RegisterCategory(notify_service.CategoryDef{Key: "mail", Label: "企业邮箱"})
	v := func(pairs ...string) []notify_service.VarDef {
		out := make([]notify_service.VarDef, 0, len(pairs)/2)
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, notify_service.VarDef{Name: pairs[i], Label: pairs[i+1]})
		}
		return out
	}
	reg := func(e notify_service.EventDef, subject, body string) {
		notify_service.RegisterEvent(e)
		notify_service.RegisterSeedTemplate(e.Key, subject, body, "")
	}
	reg(notify_service.EventDef{Key: EventOpened, Label: "企业邮箱开通成功", Category: "mail",
		Vars: v("domain", "邮箱域名", "edition", "版本", "users", "用户数", "expires_at", "到期时间")},
		"企业邮箱已开通：{domain}",
		`<p>您的企业邮箱「{domain}」（{edition}，{users} 个用户）已开通，到期时间 {expires_at}。</p><p>请先在控制台「企业邮箱」里设置管理员密码，再按页面提示添加解析记录。</p>`)
	reg(notify_service.EventDef{Key: EventRenewed, Label: "企业邮箱续费成功", Category: "mail",
		Vars: v("domain", "邮箱域名", "expires_at", "新到期时间")},
		"企业邮箱续费成功：{domain}", `<p>您的企业邮箱「{domain}」已续费成功，新的到期时间 {expires_at}。</p>`)
	reg(notify_service.EventDef{Key: EventUpdated, Label: "企业邮箱变更完成", Category: "mail",
		Vars: v("domain", "邮箱域名", "action", "操作", "detail", "结果")},
		"企业邮箱{action}成功：{domain}", `<p>您的企业邮箱「{domain}」{action}已完成：{detail}。</p>`)
	reg(notify_service.EventDef{Key: EventTaskFailed, Label: "企业邮箱操作失败", Category: "mail",
		Vars: v("domain", "邮箱域名", "action", "操作", "reason", "原因", "refund", "退款说明")},
		"企业邮箱{action}失败：{domain}", `<p>企业邮箱「{domain}」{action}失败：{reason}</p><p>{refund}。</p>`)
	reg(notify_service.EventDef{Key: EventDomainRejected, Label: "企业邮箱域名不能使用", Category: "mail",
		Vars: v("domain", "邮箱域名", "reason", "原因")},
		"企业邮箱没能开通：{domain} 不能使用",
		`<p>域名「{domain}」不能开通企业邮箱：{reason}</p><p>邮箱已退回「待绑定域名」，请在控制台换一个域名重新绑定，费用不受影响。</p>`)
	reg(notify_service.EventDef{Key: EventExpiring, Label: "企业邮箱即将到期", Category: "mail",
		Vars: v("domain", "邮箱域名", "days", "剩余天数", "expires_at", "到期时间")},
		"企业邮箱到期提醒：{domain} 还有 {days} 天到期",
		`<p>您的企业邮箱「{domain}」将于 {expires_at} 到期（还有 {days} 天）。</p><p>过期后邮箱会停止收发，请及时续费；已开启自动续费的请确保余额充足。</p>`)
	reg(notify_service.EventDef{Key: EventExpired, Label: "企业邮箱已过期", Category: "mail",
		Vars: v("domain", "邮箱域名", "expires_at", "到期时间")},
		"企业邮箱已过期：{domain}", `<p>您的企业邮箱「{domain}」已于 {expires_at} 过期，可能已停止收发。请尽快续费。</p>`)
	reg(notify_service.EventDef{Key: EventAutoRenewFail, Label: "企业邮箱自动续费失败", Category: "mail",
		Vars: v("domain", "邮箱域名", "amount", "续费金额", "reason", "原因")},
		"企业邮箱自动续费失败：{domain}",
		`<p>企业邮箱「{domain}」自动续费没有成功（{reason}），续费金额 {amount} 元。</p><p>请充值或手动续费，避免邮箱过期。</p>`)
	reg(notify_service.EventDef{Key: EventTaskSuspended, Label: "企业邮箱任务挂起（需处理）", Category: "admin", Ops: true,
		Vars: v("domain", "邮箱域名", "action", "操作", "reason", "原因", "task_no", "任务号")},
		"企业邮箱任务挂起需处理：{domain}",
		`<p>企业邮箱「{domain}」的{action}任务（{task_no}）已挂起：{reason}</p><p>请到后台「企业邮箱 › 上游任务」处理。</p>`)
}

var actionLabels = map[string]string{
	entity.MailActionCreate:       "开通",
	entity.MailActionRenew:        "续费",
	entity.MailActionAddUsers:     "增加用户",
	entity.MailActionUpgrade:      "升级版本",
	entity.MailActionChangeDomain: "换绑域名",
}

// ActionLabel 动作的中文名。
func ActionLabel(a string) string {
	if l, ok := actionLabels[a]; ok {
		return l
	}
	return a
}

// notifyDisabled 测试里关掉异步通知（测试库里没有邮件渠道，免得协程在测试结束后还在跑）。
var notifyDisabled bool

// sendTenant 给租户发一条（站内信 + 已启用的邮件/短信渠道），不阻塞调用方。
func sendTenant(ctx context.Context, tenantID int64, event, key string, vars map[string]string) {
	if notifyDisabled || tenantID <= 0 || !dbReady() {
		return
	}
	c := bg(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("mail notify %s panic: %v", event, r)
			}
		}()
		cctx, cancel := context.WithTimeout(c, 30*time.Second)
		defer cancel()
		notify_service.Dispatch(cctx, notify_service.BuildNotice(cctx, tenantID, event, key, vars))
	}()
}

// sendOps 给运营发（钉钉/企微/Webhook + 官网「联系我们」里配的客服邮箱）。
func sendOps(ctx context.Context, event, key string, vars map[string]string) {
	if notifyDisabled || !dbReady() {
		return
	}
	c := bg(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("mail ops notify %s panic: %v", event, r)
			}
		}()
		cctx, cancel := context.WithTimeout(c, 30*time.Second)
		defer cancel()
		n := notify_service.BuildNotice(cctx, 0, event, key, vars)
		n.ToEmail = opsEmail(cctx)
		notify_service.Dispatch(cctx, n)
	}()
}

func opsEmail(ctx context.Context) string {
	var v string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT config_value FROM site_configs WHERE config_key = 'contact.email'`).Scan(&v); err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}
