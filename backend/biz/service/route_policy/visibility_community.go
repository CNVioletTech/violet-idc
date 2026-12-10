package route_policy

import "context"

// isApprovedReseller 社区版没有代理商。可见范围「仅会员」「仅代理商」在社区版不可用
// （edition.RouteHas 为 false，Visible 直接按看不到处理），这里只是占位。
func isApprovedReseller(context.Context, int64) bool { return false }
