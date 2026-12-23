// Package billingcycle 计费周期字符串的认法：历史 / 展示写法归一（Normalize），到期日加 N 个周期（Add）。
//
// 放在 pkg 是为了三处共用一个算法（#116 R11）：手动续费（repo.addCycle，客户续费单和管理员后台续费都落到它）、
// 续费预览（pricing_service.RenewalPreview）、自动续费（billing_engine.addBillingCycleTime）。repo 被 pricing_service 依赖，
// 引用不了 pricing_service，以前三处各写一张 switch、认法各不相同：迁移来的半年付（semiannually）手动续费只延 1 个月
// （收的却是半年的钱），按天付（daily）三处都按 1 个月延。别名表原来在 pricing_service（cycleAliases），一起搬到这里；
// pricing_service.NormalizeCycle 仍是对外入口，就是本包的 Normalize。
package billingcycle

import (
	"strings"
	"time"
)

// aliases 历史/展示写法 → 规范值（pricing_service.cycleNames 那几个：monthly / quarterly / semi_annually / annually / hourly）。
//
// 库里落的一直是规范值，但周期字符串还从几个地方流进来：
// 运营在官网模板里手填的 "月"/"年"、service_instance 早期写入的 half_yearly/6m、
// 出账引擎认的 yearly/year、魔方迁移写进来的 semiannually。各处此前各带一张别名表且互不相同
// （service_instance_service/mapper.go 认 1m/3m/6m/1y，billing_engine 认 yearly/year，
// sitecms 认中文），同一个 "6m" 在一处是半年、在另一处回落成月付。
// 别名一律在这里收口，新增写法只改这一张表。
var aliases = map[string]string{
	"month": "monthly", "1m": "monthly", "月": "monthly", "monthly": "monthly",
	"quarter": "quarterly", "3m": "quarterly", "季": "quarterly", "季度": "quarterly", "quarterly": "quarterly",
	"half_yearly": "semi_annually", "halfyearly": "semi_annually", "semiannually": "semi_annually",
	"6m": "semi_annually", "半年": "semi_annually", "semi_annually": "semi_annually",
	"yearly": "annually", "year": "annually", "annual": "annually", "1y": "annually",
	"年": "annually", "annually": "annually",
	"hour": "hourly", "1h": "hourly", "小时": "hourly", "hourly": "hourly",
}

// Normalize 把任意历史写法归一到规范值；认不出返回空串。
func Normalize(name string) string {
	return aliases[strings.ToLower(strings.TrimSpace(name))]
}

// OneOff 一次性、免费这类不按期付钱的周期（自建的 one_time，迁移来的 onetime、free）。
func OneOff(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "onetime", "one_time", "one-time", "once", "一次性", "free", "免费":
		return true
	}
	return false
}

// Add 以 base 为起点叠加 periods 个周期（periods <= 0 按 1 期）。
//
// 先过 Normalize；认不出时按原样（小写、去空白）再判一次：biennially / triennially / daily 没有整型编号，不进别名表
// （那张表服务的是下单 / 购物车那条按整型走的路径，见 pricing_service 的 cycleNames 注释），但方案侧和迁移数据里有，
// 认不出的话两年付每次只推一个月。daily 是迁移来的按天付，加 periods 天。
//
// 认不出的写法仍按月：宁可少延（下个周期还会再出一次账、可人工纠正），也不能多延（多延就是白送服务）。
func Add(base time.Time, cycle string, periods int) time.Time {
	if periods <= 0 {
		periods = 1
	}
	c := Normalize(cycle)
	if c == "" {
		c = strings.ToLower(strings.TrimSpace(cycle))
	}
	switch c {
	case "hourly":
		return base.Add(time.Duration(periods) * time.Hour)
	case "daily":
		return base.AddDate(0, 0, periods)
	case "quarterly":
		return base.AddDate(0, 3*periods, 0)
	case "semi_annually":
		return base.AddDate(0, 6*periods, 0)
	case "annually":
		return base.AddDate(periods, 0, 0)
	case "biennially":
		return base.AddDate(2*periods, 0, 0)
	case "triennially":
		return base.AddDate(3*periods, 0, 0)
	default: // monthly + 认不出的写法
		return base.AddDate(0, periods, 0)
	}
}
