package notify_service

import (
	"context"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"strings"

	"Printf/backend_template/internal/configrows"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
)

// 运营侧渠道：不面向租户收件人，也不受租户通知偏好约束。
var opsChannels = map[string]bool{
	"dingtalk": true,
	"wecom":    true,
	"webhook":  true,
}

// IsOpsChannel 渠道是否为运营侧（钉钉/企微/Webhook）。
func IsOpsChannel(name string) bool { return opsChannels[name] }

// defaultOpsEvents 运营渠道默认推的事件：有人下单、有人付款、客户流失预警。
// 「余额不足」「即将到期」这些是写给客户看的提醒，推到运营群里只会刷屏
// （内测反馈：企微机器人每小时收一条某客户的余额不足提醒，还以为是发错人了）。
var defaultOpsEvents = map[string]bool{
	EventOrderCreated: true, EventOrderPaid: true, "health.high_risk": true, EventSiteLead: true,
}

// opsWantsEvent 运营渠道要不要推这个事件：读 config 表 notify.ops_events（逗号分隔），
// 没配用默认清单；Ops 标记的事件（本来就只给运营）一律推。
func opsWantsEvent(ctx context.Context, event string) bool {
	// 后台「通知测试」恒放行：它的用途就是验证渠道通不通，被白名单挡掉等于没法测
	if event == EventNotifyTest {
		return true
	}
	if d := eventDef(event); d != nil && d.Ops {
		return true
	}
	if globals.DB != nil && globals.DB.Pool != nil {
		if v := strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, "notify.ops_events")); v != "" {
			for _, k := range strings.Split(v, ",") {
				if strings.TrimSpace(k) == event {
					return true
				}
			}
			return false
		}
	}
	return defaultOpsEvents[event]
}

// tenantNotifyMuted 读 tenants.notify_muted（管理员在客户资料里关掉了邮件/短信）。
// 查不到 / 库不可用一律视为未关闭（fail-open，与 LoadPrefs 同一取向）。
func tenantNotifyMuted(ctx context.Context, tenantID int64) bool {
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var muted int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT notify_muted FROM tenants WHERE id = $1`, tenantID).Scan(&muted); err != nil {
		return false
	}
	return muted == 1
}

// LoadPrefs 读租户通知偏好（渠道名/事件名 → bool）。
// 无记录返回空 map；键缺省视为开启（fail-open：没配置过 = 全收）。
func LoadPrefs(ctx context.Context, tenantID int64) map[string]bool {
	out := map[string]bool{}
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	var raw []byte
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT prefs FROM tenant_notify_prefs WHERE tenant_id = $1`, tenantID).Scan(&raw); err != nil {
		return out
	}
	if err := sonic.Unmarshal(raw, &out); err != nil {
		// 偏好 JSON 坏了：静默当空值会让用户以为"偏好没保存上"，至少留条线索
		hlog.CtxWarnf(ctx, "notify prefs: tenant=%d 偏好 JSON 无法解析，按默认处理: %v", tenantID, err)
	}
	return out
}

// prefAllows 偏好是否允许（键不存在 = 允许）。
func prefAllows(prefs map[string]bool, key string) bool {
	if v, ok := prefs[key]; ok {
		return v
	}
	return true
}

// SavePrefs 覆盖保存租户通知偏好（upsert）。
func SavePrefs(ctx context.Context, tenantID int64, prefs map[string]bool) error {
	raw, err := sonic.Marshal(prefs)
	if err != nil {
		return err
	}
	_, err = globals.DB.Pool.Exec(ctx, `
		INSERT INTO tenant_notify_prefs (tenant_id, prefs, updated_at)
		VALUES ($1, $2::jsonb, NOW())
		ON CONFLICT (tenant_id) DO UPDATE SET prefs = EXCLUDED.prefs, updated_at = NOW()`,
		tenantID, string(raw))
	return err
}

// PrefCatalog 偏好设置页可配置项：渠道与事件清单（含中文说明）。
// 只列客户侧渠道；事件与 pkg/mq 计费预警事件对应。
func PrefCatalog() (channels, events []PrefItem) {
	channels = []PrefItem{
		{Key: "email", Label: "邮件"},
		{Key: "sms", Label: "短信"},
		{Key: "wechat_mp", Label: "微信公众号"},
	}
	events = []PrefItem{
		{Key: "service.expiring", Label: "服务到期提醒"},
		{Key: EventServiceAutoRenewFailed, Label: "自动续费扣款失败提醒"},
		{Key: "account.low_balance", Label: "余额不足提醒"},
		{Key: "invoice.generated", Label: "新账单通知"},
		{Key: "invoice.overdue", Label: "账单逾期提醒"},
		{Key: "service.suspended", Label: "服务停机通知"},
	}
	return
}

// PrefItem 偏好项。
type PrefItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// PrefCatalogEnabled 同 PrefCatalog，但渠道只列平台已启用的通知插件：
// 没启用短信/公众号时页面上还摆着开关，客户会以为是自己没配好。
func PrefCatalogEnabled() (channels, events []PrefItem) {
	all, events := PrefCatalog()
	if globals.PluginManager == nil {
		return all, events
	}
	for _, ch := range all {
		if globals.PluginManager.IsEnabled(ch.Key) {
			channels = append(channels, ch)
		}
	}
	if channels == nil {
		channels = []PrefItem{}
	}
	return channels, events
}
