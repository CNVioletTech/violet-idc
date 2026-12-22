package admin_config_service

import (
	"context"
	"strings"

	"Printf/backend_template/pkg/errdetail"
)

// managedElsewhere 有专门设置页的配置键 → 去哪一页改（2.6.3.1 新增-4）。
//
// 这些键背后有联动：换本位币要把余额、订单一起折算，入口码要校验格式、刷缓存，更新通道只许选有效值……
// 走「系统配置」的通用增删改只动这一行，联动全跳过（直接把 currency.base 改掉，重启后所有金额按新币种理解）。
// 通用接口一律拒绝（code.ConfigManagedElsewhere），读不受影响。新加专门页的键记得补进来。
var managedElsewhere = map[string]string{
	"currency.base":              "请到「币种与汇率」修改（更换本位币会把余额和订单一起折算，直接改这一行不会折算）",
	"exchange_rate.auto_daily":   "请到「币种与汇率」修改",
	"admin.entry_code":           "请到「后台入口」修改",
	"update.channel":             "请到「在线更新」修改",
	"referral.rate":              "请到「返佣结算」修改",
	"referral.settle_delay_days": "请到「返佣结算」修改",
	"referral.enabled":           "请到「返佣结算」修改",
}

// rejectManagedKey 键有专门设置页时记下去哪一页改，返回 true（调用方回 code.ConfigManagedElsewhere）。
func rejectManagedKey(ctx context.Context, key string) bool {
	hint, ok := managedElsewhere[strings.TrimSpace(key)]
	if ok {
		errdetail.Set(ctx, hint)
	}
	return ok
}
