package plugin

import "context"

// ActionPanelLogin 「一键登录上游面板」动作的键，各渠道统一用它：过户改上游归属期间，本站按这个键把动作关掉。
const ActionPanelLogin = "panel_login"

// OwnerChange 上游改归属走到哪了。
type OwnerChange struct {
	// Done 上游已经是新主人的了。
	Done bool
	// TaskID 上游的异步任务号。没做完时本站记着，下次带回来只查进度、不重新发起；
	// 返回错误时也看它：非空 = 上游那条任务还在（只是这次没查到），空 = 上游没有在办的任务，下次重新发起。
	TaskID string
}

// OwnerChanger 可选能力：机器开在客户自己的上游用户名下的渠道，本站过户以后到上游改归属（#124 exec-19）。
//
// 本站先改、上游随后由后台任务改，所以 ChangeOwner 会被反复调用，要求做几遍结果都一样：
// 先看上游现在是谁的、是不是正在改，已经是新主人的直接 Done，正在改的只等不重发。
type OwnerChanger interface {
	// OwnedByCustomer 按当前配置，机器是不是开在客户自己的上游用户名下。不是的话过户不用动上游。
	OwnedByCustomer() bool
	// ChangeOwner 让这台机器归本站租户 tenantID；taskID 是上一次返回的任务号，没有就空。
	// 上游那边没有这个客户的用户时先建。需要人处理的（上游改到一半失败、机器是错误状态）返回包着 ErrNeedsManual 的错误。
	ChangeOwner(ctx context.Context, ref ResourceRef, tenantID int64, taskID string) (OwnerChange, error)
}
