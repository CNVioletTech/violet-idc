package license

// 社区版 / 商业版两种构建下授权的不同口径（契约见授权服务器 docs/smart-community-update.md）。
//
//	              商业版构建                      社区版构建
//	社区证书      当作未授权，不解锁任何东西      正常：只用于在线更新与已购插件
//	吊销/到期/不符 只读降级                        不降级、不只读，只关在线更新（state=update_off）
//	未激活        LicenseGuard 拦截               什么都不拦（不激活也能用全部开源功能）
//	收费插件      证书 features 列出才能启用       同左，且证书失效时跟着锁上；没启用授权时锁着

import (
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/licensecore"
)

// StateUpdateOff 社区版构建专用：授权被吊销 / 到期 / 绑定不符 / 太久没回连。
// 社区版的全部开源功能照常，只是在线更新不可用（已购插件跟着锁上）。商业版构建里不会出现这个状态。
const StateUpdateOff State = "update_off"

const (
	msgCommunityCertInPro  = "这是社区版授权码，只能用于社区版。商业版请填写商业授权码"
	msgCommunityNeedDomain = "社区授权必须上报站点域名：请在配置文件里填 APP_LICENSE_DOMAIN（本站对外访问的域名）后重启"
	msgCommunityUnlicensed = "社区版不激活也能使用全部功能；在线更新和购买插件需要免费社区授权码"
)

// community 本管理器是否按社区版口径工作。
func (m *Manager) community() bool { return m.edition == edition.Community }

// isCommunityCert 证书是不是免费社区授权。
func isCommunityCert(p *licensecore.Payload) bool {
	return p != nil && p.Edition == licensecore.EditionCommunity
}

// communityStatus 把商业版口径的状态换成社区版口径：只读降级一律改成「在线更新已关闭」。
func communityStatus(st Status) Status {
	switch st.State {
	case StateReadOnly:
		st.State = StateUpdateOff
		if st.Message == "" {
			st.Message = "授权不可用"
		}
		st.Message = communityMessage(st.Message)
	case StateUnlicensed:
		if st.LastError == "" {
			st.Message = msgCommunityUnlicensed
		}
	}
	st.GraceUntil, st.DaysLeft = graceForCommunity(st)
	return st
}

// communityMessage 去掉商业版文案里「进入只读模式 / 无法下单」那半句，换成社区版的实际后果。
func communityMessage(msg string) string {
	for _, cut := range []string{"，系统已进入只读模式", "系统已进入只读模式", "，系统进入只读模式", "系统进入只读模式"} {
		if i := indexOf(msg, cut); i >= 0 {
			msg = msg[:i]
			break
		}
	}
	return msg + "。在线更新已关闭，社区版功能照常使用。"
}

// graceForCommunity 宽限期对社区版没有「降级倒计时」的含义，只在 grace 状态保留数字给界面提示。
func graceForCommunity(st Status) (int64, int) {
	if st.State == StateGrace {
		return st.GraceUntil, st.DaysLeft
	}
	return 0, 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// UpdateLicenseID 更新检查带的授权码（X-License-Id）。证书过期、被吊销也照样带上：
// 更新检查用的是授权码本身，由服务端告诉我们为什么不给（license_revoked 之类），不需要证书有效。
func (m *Manager) UpdateLicenseID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.payload == nil {
		return ""
	}
	return m.payload.Jti
}

// Domain 本站域名（规范化后），更新检查与激活上报的就是它。
func (m *Manager) Domain() string { return m.domain }

// Edition 本管理器按哪个构建的口径工作。
func (m *Manager) Edition() string { return m.edition }
