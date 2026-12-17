package migrate

import (
	"strconv"
	"strings"
)

// 本平台周期词汇：monthly / quarterly / semiannually / annually / biennially / triennially /
// hourly / daily / onetime / free / ontrial。老财务与 v10 的英文周期词几乎一致，
// 只有 hour / day 要规整；v10 的主机还会以「秒数」或中文名描述周期。

// CycleFromWord 英文周期词 → 本平台词汇。
func CycleFromWord(w string) string {
	switch strings.ToLower(strings.TrimSpace(w)) {
	case "monthly", "month":
		return "monthly"
	case "quarterly", "quarter":
		return "quarterly"
	case "semiannually", "semi-annually", "halfyear":
		return "semiannually"
	case "annually", "yearly", "year":
		return "annually"
	case "biennially":
		return "biennially"
	case "triennially":
		return "triennially"
	case "hour", "hourly":
		return "hourly"
	case "day", "daily":
		return "daily"
	case "onetime", "one-time", "once":
		return "onetime"
	case "free":
		return "free"
	case "ontrial", "trial":
		return "ontrial"
	}
	return strings.ToLower(strings.TrimSpace(w))
}

// CycleFromSeconds v10 的 billing_cycle_time（秒）→ 周期词；认不出返回 ""。
func CycleFromSeconds(sec int64) string {
	const day = 86400
	switch {
	case sec <= 0:
		return ""
	case sec == 3600:
		return "hourly"
	case sec == day:
		return "daily"
	case sec >= 28*day && sec <= 31*day:
		return "monthly"
	case sec >= 89*day && sec <= 93*day:
		return "quarterly"
	case sec >= 180*day && sec <= 186*day:
		return "semiannually"
	case sec >= 360*day && sec <= 371*day:
		return "annually"
	case sec >= 720*day && sec <= 742*day:
		return "biennially"
	case sec >= 1080*day && sec <= 1113*day:
		return "triennially"
	}
	return ""
}

// CycleFromChinese v10 的中文周期名 → 周期词；认不出返回 ""。
func CycleFromChinese(name string) string {
	switch strings.TrimSpace(name) {
	case "月付", "月", "一个月", "1个月":
		return "monthly"
	case "季付", "季", "三个月", "3个月":
		return "quarterly"
	case "半年付", "半年", "六个月", "6个月":
		return "semiannually"
	case "年付", "年", "一年", "1年", "十二个月", "12个月":
		return "annually"
	case "两年付", "两年", "2年":
		return "biennially"
	case "三年付", "三年", "3年":
		return "triennially"
	case "小时", "每小时":
		return "hourly"
	case "天", "每天", "日":
		return "daily"
	case "一次性":
		return "onetime"
	case "免费":
		return "free"
	case "试用":
		return "ontrial"
	}
	return ""
}

// money 把来源的金额串规整成两位小数字符串（空/非法 → "0"）。
func money(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "0"
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return "0"
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}

func isZeroMoney(s string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err != nil || f == 0
}
