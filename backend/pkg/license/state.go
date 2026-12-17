package license

import (
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// State 授权状态。
type State string

const (
	// StateUnlicensed 从未激活。全新部署的默认状态：全部功能照常，只是不能在线更新、收费插件不能用。
	StateUnlicensed State = "unlicensed"
	// StateActive 正常。
	StateActive State = "active"
	// StateGrace 宽限中。证书还没过期，但已经连不上授权服务器一段时间了。
	// 一切照常（收费插件也照用），只是提醒——网络抖动、我们自己的服务器维护，
	// 都不该让收费插件立刻停掉。
	StateGrace State = "grace"
	// StateUnavailable 授权不可用：证书过期、被吊销、绑定的域名 / 机器对不上，或者太久连不上授权服务器。
	//
	// 2.6.2.0 及以前商业版在这一档是「全站只读」。2.6.3.0 起授权只管两件事，所以后果只有两条：
	// 在线更新关闭、收费插件停用（见 pkg/plugin 的 Effective）。别的功能一律照常。
	// 2.6.2.0 的老社区版把这一档叫 update_off，老商业版叫 readonly；现在统一叫 unavailable（和前端约好的）。
	StateUnavailable State = "unavailable"
)

// 给管理员看的固定说法。
const (
	// MsgUnlicensed 没激活时的说明：不是故障。
	MsgUnlicensed = "还没有激活授权。不激活也能使用全部功能；在线更新和收费插件需要授权码（免费的社区授权码就行）"
	// MsgNeedDomain 没配本站域名时激活不了。
	MsgNeedDomain = "激活授权必须上报站点域名：请在配置文件里填 APP_LICENSE_DOMAIN（本站对外访问的域名）后重启"
	// msgOffTail 授权不可用时的实际后果，接在原因后面。
	msgOffTail = "：在线更新已关闭，收费插件已停用，其它功能照常使用。"
)

// GraceDuration 宽限期长度。
//
// 从"最后一次成功回连"开始算，而不是从证书过期开始算——
// 证书本身有 14 天有效期，如果等它过期再给 14 天，实际就是 28 天，
// 远超我们想给的容忍度。
const GraceDuration = 14 * 24 * time.Hour

// CheckinInterval 回连间隔。证书 14 天有效期的一半，
// 留一倍余量给失败重试。
const CheckinInterval = 7 * 24 * time.Hour

// Status 对外暴露的授权状态快照。
type Status struct {
	State     State  `json:"state"`
	Licensee  string `json:"licensee"`
	Product   string `json:"product"`
	Edition   string `json:"edition"`
	LicenseID string `json:"license_id"`
	Domain    string `json:"domain"`
	MachineID string `json:"machine_id"`

	ExpiresAt   int64 `json:"expires_at"`   // 证书到期
	LastCheckin int64 `json:"last_checkin"` // 最后一次成功回连
	GraceUntil  int64 `json:"grace_until"`  // 宽限期截止；0 表示不在宽限期
	DaysLeft    int   `json:"days_left"`    // 距离授权不可用（在线更新关闭、收费插件停用）还有几天

	Limits   map[string]int64 `json:"limits"`
	Features []string         `json:"features"`

	// Service 回连时授权服务器附带的售后服务信息，只用来显示（见 service.go）。老授权服务器不给，为 nil。
	Service *Service `json:"service"`

	// Message 给管理员看的一句话说明。状态不正常时前端拿它显示横幅。
	Message string `json:"message"`
	// LastError 最近一次回连失败的原因。排查用。
	LastError string `json:"last_error"`

	// BuildEdition 本程序上报的版本值，固定 oss。Edition 是证书里的 edition（这份授权是哪一类），
	// 两回事；证书的 edition 只用来显示，不许拿它做任何判断。
	BuildEdition string `json:"build_edition"`
}

// Degraded 授权是不是不在「正常」状态（界面据此显示提示）。不代表任何功能受限：
// 未激活、宽限中、授权不可用都算，后果最多是不能在线更新、收费插件不能用。
func (s *Status) Degraded() bool {
	return s.State != StateActive
}

// evaluate 由证书与最后回连时间推导当前状态。
//
// 单独抽出来是为了能脱离网络和文件系统测试——授权状态机的边界条件
// （刚好到期、刚好宽限期满）如果只能靠改系统时间来验，就等于验不了。
func evaluate(p *licensecore.Payload, lastCheckin int64, now time.Time, lastErr string) Status {
	if p == nil {
		msg := MsgUnlicensed
		if lastErr != "" {
			// 激活失败过就把原因说出来。「该授权已绑定其它机器」比
			// 「尚未激活」有用得多——后者会让人以为是自己忘了填。
			msg = lastErr
		}
		return Status{State: StateUnlicensed, LastError: lastErr, Message: msg}
	}

	st := Status{
		Licensee: p.Sub, Product: p.Product, Edition: p.Edition,
		LicenseID: p.Jti, Domain: p.Domain, MachineID: p.MachineID,
		ExpiresAt: p.Exp, LastCheckin: lastCheckin,
		Limits: p.Limits, Features: p.Features, LastError: lastErr,
	}

	// 证书已过期：说明续签已经失败了至少一个 TokenTTL。
	//
	// Exp == 0 表示**永不过期**（licensecore.Verify 里 `p.Exp > 0 &&` 就是这个
	// 约定）。这里少了那半个判断，永久授权的 Exp=0 会让 now > 0 恒成立，
	// 于是永久证书一启动就被判成"证书已过期"。
	if p.Exp > 0 && now.Unix() > p.Exp {
		st.State = StateUnavailable
		st.Message = "授权证书已过期" + msgOffTail + "请检查服务器能否连上授权服务器，然后点「立即验证」。"
		return st
	}

	// 从没成功回连过（离线导入的证书就是这种情况）：
	// 证书本身有效就认，不强制它必须联网。
	if lastCheckin == 0 {
		st.State = StateActive
		return st
	}

	graceUntil := time.Unix(lastCheckin, 0).Add(GraceDuration)
	st.GraceUntil = graceUntil.Unix()
	left := int(graceUntil.Sub(now).Hours() / 24)
	st.DaysLeft = left

	switch {
	case now.After(graceUntil):
		st.State = StateUnavailable
		st.Message = "已连续 14 天无法连接授权服务器" + msgOffTail + "请检查服务器网络，恢复后会自动恢复。"
	case now.Sub(time.Unix(lastCheckin, 0)) > CheckinInterval+24*time.Hour:
		// 超过一次回连周期还没连上才提示。正常节奏下（7 天一次）
		// 不应该弹这个横幅，否则天天见就没人看了。
		st.State = StateGrace
		st.GraceUntil = graceUntil.Unix()
		if left <= 0 {
			left = 0
		}
		// 写明哪天会停：微信支付这类收费插件到那天会停用，提醒必须做足（接口约定待定 3）
		st.Message = "无法连接授权服务器。如果一直连不上，" + graceUntil.Format("2006-01-02") + "（还有 " + itoa(left) +
			" 天）起在线更新关闭、收费插件停用，其它功能不受影响。请检查服务器网络。"
	default:
		st.State = StateActive
		st.GraceUntil = 0
		st.DaysLeft = 0
	}
	return st
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func tsString(sec int64) string {
	if sec <= 0 {
		return "-"
	}
	return time.Unix(sec, 0).Format("2006-01-02")
}
