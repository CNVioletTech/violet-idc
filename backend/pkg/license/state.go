package license

import (
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// State 授权状态。
type State string

const (
	// StateUnlicensed 从未激活。全新部署的默认状态。
	StateUnlicensed State = "unlicensed"
	// StateActive 正常。
	StateActive State = "active"
	// StateGrace 宽限期。证书还没过期，但已经连不上授权服务器一段时间了。
	// 功能完全正常，只是提醒——网络抖动、我们自己的服务器维护，
	// 都不该让客户的系统立刻残废。
	StateGrace State = "grace"
	// StateReadOnly 只读降级。宽限期耗尽或证书已失效。
	// 已开通的实例继续跑（客户的业务不能因为我们的授权问题而中断），
	// 登录、查看正常，但下单、开通、改配置这些"扩大使用范围"的动作被拦。
	StateReadOnly State = "readonly"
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
	DaysLeft    int   `json:"days_left"`    // 距离只读降级还有几天

	Limits   map[string]int64 `json:"limits"`
	Features []string         `json:"features"`

	// Message 给管理员看的一句话说明。状态不正常时前端拿它显示横幅。
	Message string `json:"message"`
	// LastError 最近一次回连失败的原因。排查用。
	LastError string `json:"last_error"`

	// BuildEdition 当前二进制的构建：community / pro（Edition 是证书里的 edition，两回事）。
	BuildEdition string `json:"build_edition"`
}

// Degraded 是否处于降级状态（需要显示横幅）。
func (s *Status) Degraded() bool {
	return s.State != StateActive
}

// evaluate 由证书与最后回连时间推导当前状态。
//
// 单独抽出来是为了能脱离网络和文件系统测试——授权状态机的边界条件
// （刚好到期、刚好宽限期满）如果只能靠改系统时间来验，就等于验不了。
func evaluate(p *licensecore.Payload, lastCheckin int64, now time.Time, lastErr string) Status {
	if p == nil {
		msg := "系统尚未激活，请在「系统设置 → 授权」中填写授权码"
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

	// 证书已过期：说明续签已经失败了至少一个 TokenTTL，直接降级。
	//
	// Exp == 0 表示**永不过期**（licensecore.Verify 里 `p.Exp > 0 &&` 就是这个
	// 约定）。这里少了那半个判断，永久授权的 Exp=0 会让 now > 0 恒成立，
	// 于是买断制客户一启动就被判成"证书已过期"、整站进只读。
	if p.Exp > 0 && now.Unix() > p.Exp {
		st.State = StateReadOnly
		st.Message = "授权证书已过期，系统已进入只读模式。已开通的服务不受影响，" +
			"但无法下单和开通新服务。请联系服务商续期。"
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
		st.State = StateReadOnly
		st.Message = "已连续 14 天无法连接授权服务器，系统进入只读模式。" +
			"已开通的服务不受影响。请检查服务器网络或联系服务商。"
	case now.Sub(time.Unix(lastCheckin, 0)) > CheckinInterval+24*time.Hour:
		// 超过一次回连周期还没连上才提示。正常节奏下（7 天一次）
		// 不应该弹这个横幅，否则天天见就没人看了。
		st.State = StateGrace
		st.GraceUntil = graceUntil.Unix()
		if left <= 0 {
			left = 0
		}
		st.Message = "无法连接授权服务器，剩余 " + itoa(left) + " 天后系统将进入只读模式。"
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
