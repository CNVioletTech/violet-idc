package license

import (
	"sync"

	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BuiltinPublicKey 编译期内置的授权公钥。
//
// 官方包构建时用 -ldflags 注入签发方的公钥：
//
//	go build -ldflags "-X Printf/backend_template/pkg/license.BuiltinPublicKey=<base64>"
//
// 公钥是公开信息，写在二进制里不是秘密——**私钥在签发方手里**，
// 拿到公钥也伪造不出证书。改二进制里的公钥同样没用：
// 那要能重新编译，能重新编译就干脆把校验删了，授权本来就防不住这种人。
// 授权要挡的是"随手复制一份给别人用"，不是有能力改二进制的对手。
var BuiltinPublicKey = ""

var (
	global   *Manager
	globalMu sync.RWMutex
)

// SetGlobal 安装全局管理器。
func SetGlobal(m *Manager) {
	globalMu.Lock()
	global = m
	globalMu.Unlock()
}

// Global 全局管理器；未启用授权时为 nil。
func Global() *Manager {
	globalMu.RLock()
	defer globalMu.RUnlock()
	return global
}

// statusOverride 仅供测试注入固定状态。
//
// 授权状态正常只能由一张**签名证书**推导出来，测试里为了验一条限额
// 去起一个授权服务器、签一张证书，成本高到没人会写测试 —— 而「证书失效后
// 收费插件停用」这些恰恰是最需要被测住的分支。这个开关只在测试里被打开，
// 生产路径永远走 Global() 上安装的真 Manager。
var (
	statusOverride   *Status
	statusOverrideMu sync.RWMutex
)

// SetStatusForTest 安装/清除测试用的固定状态（传 nil 清除）。
func SetStatusForTest(st *Status) {
	statusOverrideMu.Lock()
	statusOverride = st
	statusOverrideMu.Unlock()
}

// CurrentStatus 当前状态。未启用授权时返回 active（没有证书、没有 features），
// 这样调用方不必到处判 nil。注意：这只是「没什么可提示的」，不代表买了收费插件——
// 收费插件一律问 Entitled。
func CurrentStatus() Status {
	statusOverrideMu.RLock()
	ov := statusOverride
	statusOverrideMu.RUnlock()
	if ov != nil {
		return *ov
	}
	m := Global()
	if m == nil {
		return Status{State: StateActive, BuildEdition: edition.Name()}
	}
	return m.Status()
}

// Valid 本地证书现在有没有效：授权状态是「正常」或「宽限中」。
// 没启用授权、没激活、证书过期、被吊销、域名 / 机器对不上，都是无效。
func Valid() bool {
	st, ok := entitleStatus()
	return ok && (st.State == StateActive || st.State == StateGrace)
}

// entitleStatus 判断收费插件用的状态。第二个返回值为 false 表示根本没启用授权（没有证书可言）。
func entitleStatus() (Status, bool) {
	statusOverrideMu.RLock()
	ov := statusOverride
	statusOverrideMu.RUnlock()
	if ov != nil {
		return *ov, true
	}
	m := Global()
	if m == nil {
		return Status{}, false
	}
	return m.Status(), true
}

// Entitled 现在能不能用某个收费插件。规则只有一句（接口约定 4.2）：
//
//	本地证书有效，并且证书 features 里有这个插件名 → 能用。否则不能用。
//
// 「证书有效」= 授权状态是正常或宽限中。所以：
//   - 没启用授权（没配公钥 / 授权服务器地址 / APP_LICENSE_ENABLED=false）、没激活 → 不能用。
//     没授权 = 没买。2.6.2.0 及以前的商业版在没启用授权时是放行的，这是有意改掉的。
//   - 被吊销、域名 / 机器不符 → 立刻不能用，不享受宽限。
//   - 连不上授权服务器 → 证书过期前照用，过期后不能用。
//   - 售后服务到期不影响：服务到期不会让证书失效（接口约定第 5 节）。
//
// features 必须**显式**列出这个名字，不做「空列表 = 全部允许」的宽松解释：
// 什么都没买的客户 features 就是空的，宽松解释会让他畅通无阻。
//
// 调用方每次用的时候现查（不缓存结果）：证书恢复有效后收费插件自动恢复，不用谁再点一遍。
func Entitled(name string) bool {
	st, ok := entitleStatus()
	if !ok || (st.State != StateActive && st.State != StateGrace) {
		return false
	}
	for _, f := range st.Features {
		if f == name {
			return true
		}
	}
	return false
}

// FeatureDemo 演示站标记。写在证书 features 里下发。
//
// 演示站是我们自己对外开放试用的那套环境：谁都能登录、随便点，
// 因此不能让访客改掉管理员账号密码（改了别人就进不去了），
// 并且每天要把访客造出来的数据清掉。这两件事都由这一个标记控制。
const FeatureDemo = "demo"

// DemoMode 当前是否为演示站。
//
// 只认证书 features 里**明确**写了 demo 的：未启用授权时 CurrentStatus 返回的 Features 为空，
// 这里天然为 false —— 演示限制是我们给自己的演示站加的，不该落到客户头上。
func DemoMode() bool {
	for _, f := range CurrentStatus().Features {
		if f == FeatureDemo {
			return true
		}
	}
	return false
}

// LogStartup 启动时打一行授权状态。
// 不正常的状态必须在启动日志里看得见 —— 否则运维要等到客户说
// "微信支付怎么没了"才知道授权出了问题。
func LogStartup() {
	m := Global()
	if m == nil {
		return
	}
	st := m.Status()
	switch st.State {
	case StateActive:
		hlog.Infof("[LICENSE] 授权正常 | %s | %s | 证书到期 %s",
			st.Licensee, orDash(st.Edition), tsString(st.ExpiresAt))
	case StateUnlicensed:
		hlog.Infof("[LICENSE] 还没有激活授权（全部功能照常；在线更新和收费插件需要授权码），机器码 %s", m.MachineIDValue())
	default:
		hlog.Warnf("[LICENSE] 授权状态 %s: %s", st.State, st.Message)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
