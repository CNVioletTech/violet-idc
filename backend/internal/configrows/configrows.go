// Package configrows 维护后台「系统配置」页里那些可调参数的出厂行。
//
// 这些键读的地方各自兜底（读不到就用默认值），但表里没有这一行的话运营根本
// 不知道有这个开关可以调 —— 于是"订单多久超时""日志保留多久"这类问题只能来问。
// 启动时补齐缺失的行（key 已存在则不动，保运营改过的值）；`smart seed` 也走这里。
package configrows

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Row 一条出厂配置。
type Row struct{ Key, Value, Title, Desc, Group string }

// Rows 出厂配置清单。value 留空 = 用代码里的默认值。desc 不能超过 64 字（config.description 是 varchar(64)）。
var Rows = []Row{
	{"billing.grace_days", "", "欠费宽限期(天)", "逾期后多少天暂停服务；留空用环境变量默认(3)", "计费催收"},
	{"billing.retain_days", "", "停机保留期(天)", "暂停后多少天终止释放；留空用环境变量默认(7)", "计费催收"},
	{"billing.late_fee_mode", "none", "滞纳金模式", "none=不收 fixed=固定金额 percent=按账单百分比", "计费催收"},
	{"billing.late_fee_value", "", "滞纳金值", "fixed 填元(如 5.00)；percent 填百分比(如 5 表示 5%)", "计费催收"},
	{"billing.order_expire_minutes", "120", "未支付订单超时(分钟)", "下单后超过这么久没付款自动取消并关闭支付单；留空用环境变量默认(2 小时)", "计费催收"},
	{"billing.payment_expire_minutes", "", "未完成支付单超时(分钟)", "充值等不挂订单的在线支付单超过这么久未付则关闭；留空同订单超时。线下充值见下一项", "计费催收"},
	{"billing.offline_recharge_expire_days", "7", "线下充值单超时(天)", "对公转账/USDT 充值单超过这么多天没传付款凭证、也没开始审核就关闭；0=不关", "计费催收"},
	{"risk.max_reg_per_ip_day", "10", "同IP注册上限/日", "同一 IP 24 小时内允许的注册数，0=不限制", "风控"},
	{"login_audit.retention_days", "90", "登录记录保留(天)", "用户/管理员登录记录超过天数自动清理，最少 7 天", "日志保留"},
	{"operation_audit.retention_days", "180", "操作日志保留(天)", "后台操作日志超过天数自动清理，最少 30 天", "日志保留"},
	{"notify.retention_days", "90", "通知发送记录保留(天)", "通知日志（邮件/短信/企微等发送结果）超过天数自动清理，最少 7 天", "日志保留"},
	{"notify.ops_events", "order.created,order.paid,health.high_risk", "运营渠道推送的事件", "钉钉/企微/Webhook 只推这些事件（逗号分隔，键见通知模板页）；余额不足等客户提醒默认不推", "通知"},
	{"delivery.endpoint_probe_minutes", "5", "接入点探测间隔(分钟)", "每隔多久对已启用的接入点做一次只读探测；0=关闭定时探测，最大 1440", "交付"},
	{"delivery.endpoint_probe_login", "0", "定时探测要登录的接入点", "1=定时探测也对每次都得重新登录上游的接入点跑；默认0只手动测，免得频繁登录", "交付"},
}

// Ensure 补齐缺失的行（被软删过的恢复可见，值保留）；失败只记日志，不影响启动。
func Ensure(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	for _, r := range Rows {
		if _, err := db.Exec(ctx, `
			INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
			VALUES ($1, $2, $3, $4, false, $5, 'text', 0)
			ON CONFLICT (key) DO UPDATE SET deleted_at = NULL, updated_at = NOW()
			WHERE config.deleted_at IS NOT NULL`,
			r.Key, r.Value, r.Desc, r.Title, r.Group); err != nil {
			log.Printf("configrows: %s: %v", r.Key, err)
		}
	}
}

// Get 读一个键的值（软删过滤）；没有返回 ""。
func Get(ctx context.Context, db *pgxpool.Pool, key string) string {
	if db == nil {
		return ""
	}
	var v string
	if err := db.QueryRow(ctx, `SELECT COALESCE(value,'') FROM config WHERE key = $1 AND deleted_at IS NULL`, key).Scan(&v); err != nil {
		return ""
	}
	return v
}
