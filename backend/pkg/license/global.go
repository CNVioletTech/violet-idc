package license

import (
	"sync"

	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BuiltinPublicKey 编译期内置的授权公钥。
//
// 商业版构建时用 -ldflags 注入签发方的公钥：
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
// 去起一个授权服务器、签一张证书，成本高到没人会写测试 —— 而限额、
// 只读降级这些恰恰是最需要被测住的分支。这个开关只在测试里被打开，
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

// CurrentStatus 当前状态。未启用授权时返回 active，
// 这样调用方不必到处判 nil —— "没开授权"就等于"授权正常"。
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

// ReadOnly 当前是否处于只读降级。
func ReadOnly() bool { return CurrentStatus().State == StateReadOnly }

// 限额键名。与签发方（授权服务器）的证书 limits 字段一一对应，
// 写错就是"限额配了但永远不生效"，所以集中定义在这里、不要就地写字面量。
const (
	// LimitMaxTenants 最多允许存在多少个租户（不含已软删的）。
	// 目前唯一被真正执行的限额，见 middleware.LicenseAllowsNewTenant。
	LimitMaxTenants = "max_tenants"
)

// Allowed 检查某个限额是否还有余量。
//
// 未配置该限额（或为 0）视为不限。current 由调用方查库得到。
func Allowed(key string, current int64) bool {
	st := CurrentStatus()
	limit, ok := st.Limits[key]
	if !ok || limit <= 0 {
		return true
	}
	return current < limit
}

// Entitled 是否拥有某个插件的使用权。
//
// 与 HasFeature 的区别是**不做「空列表 = 全部允许」的宽松解释**：
// 那条规则对「功能开关」是对的（老证书没有 features 字段，不该因此
// 少了功能），但对「买没买这个插件」正好相反 —— 什么都没买的客户
// features 就是空的，宽松解释会让他畅通无阻。
//
// 未启用授权时（开源/自建部署）一律放行：那种场景本来就不该被授权挡住。
func Entitled(name string) bool {
	m := Global()
	if m == nil {
		// 社区版：收费插件靠授权解锁，没启用授权就是没买（商业版保持「未启用授权一律放行」）
		return !edition.IsCommunity()
	}
	st := m.Status()
	if m.community() && st.State != StateActive && st.State != StateGrace {
		// 社区版证书失效（过期续签不了、被吊销、绑定不符）时已购插件随之锁上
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
// 判定刻意走 CurrentStatus().Features 而不是 HasFeature：
//   - HasFeature 把"features 为空"解释成"全都包含"，用在这里
//     会让每一个老证书的客户站都变成演示站，每天自己清库；
//   - Entitled 虽然严格，但未启用授权时一律放行，同样会误伤
//     开源/自建部署。
//
// 未启用授权时 CurrentStatus 返回的 Features 为空，因此这里天然为 false ——
// 演示限制是我们给自己的演示站加的，不该落到客户头上。
func DemoMode() bool {
	for _, f := range CurrentStatus().Features {
		if f == FeatureDemo {
			return true
		}
	}
	return false
}

// HasFeature 是否包含某功能。features 为空视为全部包含。
func HasFeature(name string) bool {
	st := CurrentStatus()
	if len(st.Features) == 0 {
		return true
	}
	for _, f := range st.Features {
		if f == name {
			return true
		}
	}
	return false
}

// LogStartup 启动时打一行授权状态。
// 不正常的状态必须在启动日志里看得见 —— 否则运维要等到客户投诉
// "下不了单"才知道授权出了问题。
func LogStartup() {
	m := Global()
	if m == nil {
		return
	}
	st := m.Status()
	switch st.State {
	case StateActive:
		hlog.Infof("[LICENSE] 授权正常 | %s | %s 版 | 证书到期 %s",
			st.Licensee, orDash(st.Edition), tsString(st.ExpiresAt))
	case StateUnlicensed:
		hlog.Warnf("[LICENSE] 系统尚未激活，机器码 %s", m.MachineIDValue())
	default:
		hlog.Warnf("[LICENSE] 授权异常(%s): %s", st.State, st.Message)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
