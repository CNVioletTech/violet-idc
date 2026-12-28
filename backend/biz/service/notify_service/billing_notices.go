package notify_service

import (
	"context"
	"fmt"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/mq"

	"github.com/bytedance/sonic"
)

// FromBillingEvent 把计费领域事件转成一条可送达的通知。
// 未知事件返回 nil（不通知）。
//
// 文案在 pkg/i18n/locales/*.json 里（notice.* 前缀），按租户的语言偏好渲染——
// 通知是异步产生的，没有请求上下文，拿不到 Accept-Language，
// 只能读 tenants.locale。
func FromBillingEvent(subject string, payload []byte) *Notice {
	return fromBillingEvent(context.Background(), subject, payload)
}

func fromBillingEvent(ctx context.Context, subject string, payload []byte) *Notice {
	var p map[string]any
	if err := sonic.Unmarshal(payload, &p); err != nil {
		return nil
	}
	tenantID := asInt64(p["tenant_id"])
	lang := localeOfTenant(ctx, tenantID)

	// 每个事件给出一组模板变量，主题与正文共用同一组。
	var (
		key  string
		vars map[string]string
	)
	switch subject {
	case mq.SubjectServiceExpiring:
		key = "service_expiring"
		vars = map[string]string{
			"name": asString(p["name"]),
			"days": fmt.Sprint(asInt64(p["days_left"])),
			// renew_notice 所在线路关了「续费」时才有内容（第三步一期），平时是空串
			"renew_notice": "",
		}
		if b, _ := p["renew_disabled"].(bool); b {
			vars["renew_notice"] = i18n.T(lang, "notice.service_expiring.renew_notice",
				map[string]string{"route": asString(p["route_name"])})
		}
	case mq.SubjectServiceAutoRenewFailed:
		key = "service_auto_renew_failed"
		vars = map[string]string{
			"name":        asString(p["name"]),
			"expires_at":  asString(p["expires_at"]),
			"renew_price": fmtAmount(asString(p["renew_price"])),
			"balance":     fmtAmount(asString(p["balance"])),
		}
	case mq.SubjectAccountLowBalance:
		key = "low_balance"
		vars = map[string]string{"balance": fmtAmount(asString(p["total_balance"]))}
	case mq.SubjectInvoiceOverdue:
		key = "invoice_overdue"
		vars = map[string]string{"invoice_no": asString(p["invoice_no"])}
	case mq.SubjectServiceSuspended:
		key = "service_suspended"
		vars = map[string]string{"instance_id": fmt.Sprint(asInt64(p["service_instance_id"]))}
	case mq.SubjectInvoiceGenerated:
		key = "invoice_generated"
		vars = map[string]string{
			"invoice_no": asString(p["invoice_no"]),
			"amount":     fmtAmount(asString(p["total_amount"])),
		}
	default:
		return nil
	}

	n := &Notice{
		TenantID: tenantID,
		Event:    subject,
		Subject:  i18n.T(lang, "notice."+key+".subject", vars),
		Content:  i18n.T(lang, "notice."+key+".content", vars),
		Vars:     vars,
	}
	// 线路停止续费的说明：接在正文后面（站内信、没有模板的渠道直接用 Content）；
	// 邮件 / 短信模板没写 {renew_notice} 的，在 resolveOutbound 里补（见 appendRenewNotice）
	if rn := vars["renew_notice"]; rn != "" {
		n.Content += "\n\n" + rn
	}
	return n
}

// localeOfTenant 取租户的语言偏好；查不到按默认语言，不因此中断通知。
func localeOfTenant(ctx context.Context, tenantID int64) string {
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return i18n.Default
	}
	var locale string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(locale, '') FROM tenants WHERE id = $1`, tenantID).Scan(&locale); err != nil {
		return i18n.Default
	}
	if l := i18n.Normalize(locale); l != "" {
		return l
	}
	return i18n.Default
}

// DispatchBillingEvent 事件 → 通知 → 送达。返回是否送达成功（外发渠道）。
func DispatchBillingEvent(ctx context.Context, subject string, payload []byte) bool {
	return DispatchBillingEventReach(ctx, subject, payload).Sent
}

// DispatchBillingEventReach 同 DispatchBillingEvent，返回站内信和外发各自的结果。
func DispatchBillingEventReach(ctx context.Context, subject string, payload []byte) Reach {
	reach, _ := dispatch(ctx, fromBillingEvent(ctx, subject, payload))
	return reach
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}

func asString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case nil:
		return ""
	}
	return fmt.Sprintf("%v", v)
}
