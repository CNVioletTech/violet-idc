package provisioner

// 上游时区（复查第四轮 N-2）：通用上游给的时间不带时区（到期日可能只给日期），按接入点配置的「上游时区」解析，没配按东八区。
//
// 以前一律按东八区解析：上游服务器（或它的 Docker 容器）在 UTC 时，东八区 0–8 点到期的机器，上游给的是前一天的日期，
// 按东八区 0 点算比真实到期早 1 天多，超过容差，第一次续费同步就多续一期（年付就是多一年）。按上游真实的时区解析后，
// 纯日期按当天 0 点算仍是「最早可能停机的时刻」，读数只偏早、偏早不超过 1 天，24 小时的容差盖得住。
//
// 老魔方财务：到期日 nextduedate 是 Unix 秒（#40 真实站点实测，带时分秒；官方 V10 对接老财务、我们自己的迁移代码也都按整数用），
// 没有时区问题，续费同步不看这一项、按 1 小时容差比（plugin.RenewToleranceExact），升级后不用逐个核对老财务接入点的时区。
// 这一项对老财务只剩两个用处：监控图的时间（上游给的是不带时区的字符串），以及万一返回日期字符串的到期日（兼容）。
//
// 魔方 V10 不用配：到期时间（due_time）、监控图时间都是 Unix 秒，没有时区问题。

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"
)

// upstreamTZKey 接入点配置项「上游时区」的键。
const upstreamTZKey = "upstream_timezone"

// upstreamTZField 接入点配置项「上游时区」。选项用固定的 UTC 偏移：不依赖主机装没装时区库，也不会填出认不出的值。
var upstreamTZField = plugin.ConfigField{
	Key: upstreamTZKey, Label: "上游时区", Type: plugin.FieldSelect, Default: "+08:00",
	Options: []plugin.Option{
		{Value: "+08:00", Label: "UTC+8 东八区（北京 / 香港 / 新加坡，默认）"},
		{Value: "+00:00", Label: "UTC（上游服务器或 Docker 容器没设时区时常见）"},
		{Value: "+09:00", Label: "UTC+9（东京 / 首尔）"},
		{Value: "+07:00", Label: "UTC+7（曼谷 / 雅加达 / 胡志明市）"},
		{Value: "+01:00", Label: "UTC+1（中欧冬令时）"},
		{Value: "-05:00", Label: "UTC-5（美东冬令时）"},
		{Value: "-08:00", Label: "UTC-8（美西冬令时）"},
	},
	Help: "上游给的到期时间、监控图时间不带时区（到期日可能只给日期）时，按这个时区解析。" +
		"上游服务器（或它的 Docker 容器）没设时区时一般是 UTC。选错会让部分机器第一次续费同步多续一期，请对照上游后台显示的时间选。",
}

// financeTZField 老魔方财务的「上游时区」：同 upstreamTZField，说明不同——老财务的到期日是 Unix 秒，续费同步不受这一项影响。
var financeTZField = func() plugin.ConfigField {
	f := upstreamTZField
	f.Help = "老魔方财务的到期日是 Unix 秒（精确到秒，没有时区问题），续费同步不受这一项影响，一般保持默认即可。" +
		"这一项只用来解析监控图的时间（上游给的是不带时区的字符串）；上游服务器没设时区时一般是 UTC。"
	return f
}()

var tzOffsetRe = regexp.MustCompile(`^(?:UTC|GMT)?([+-])(\d{1,2})(?::?(\d{2}))?$`)

// upstreamLocation 解析「上游时区」：空按东八区；"+08:00" / "-05:00" / "UTC+8" 这类固定偏移；"UTC" / "GMT" / "Z"；
// 主机装了时区库时也认 IANA 名（如 "Asia/Tokyo"）。认不出返回错误（不悄悄退回东八区，免得按错的时区续费）。
func upstreamLocation(v string) (*time.Location, error) {
	v = strings.TrimSpace(v)
	switch strings.ToUpper(v) {
	case "":
		return cstZone, nil
	case "UTC", "GMT", "Z", "+00:00", "-00:00":
		return time.UTC, nil
	}
	if m := tzOffsetRe.FindStringSubmatch(strings.ToUpper(v)); m != nil {
		h, _ := strconv.Atoi(m[2])
		mins := 0
		if m[3] != "" {
			mins, _ = strconv.Atoi(m[3])
		}
		if h > 14 || mins >= 60 {
			return nil, fmt.Errorf("上游时区「%s」超出范围", v)
		}
		off := h*3600 + mins*60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(fmt.Sprintf("UTC%s%02d:%02d", m[1], h, mins), off), nil
	}
	if loc, err := time.LoadLocation(v); err == nil {
		return loc, nil
	}
	return nil, fmt.Errorf("上游时区「%s」认不出（填 +08:00、+00:00 这样的偏移）", v)
}

// upstreamLocOf 接入点配置里的上游时区；认不出返回包着 ErrNeedsManual 的错误（续费同步转待人工，修好配置再重试）。
func upstreamLocOf(cfg map[string]string) (*time.Location, error) {
	loc, err := upstreamLocation(cfg[upstreamTZKey])
	if err != nil {
		return nil, fmt.Errorf("%w：接入点配置的%v，按错的时区读到期日可能多续或少续，先改好接入点配置", plugin.ErrNeedsManual, err)
	}
	return loc, nil
}
