package notify_service

import (
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 群发每批多少个客户、批与批之间歇多久：邮件短信是一个一个发的，歇一下免得把发信服务器打满。
const broadcastBatch = 100

var broadcastPause = time.Second

// BroadcastResult 群发结果。
type BroadcastResult struct {
	Total int // 应该通知多少个客户
	Inbox int // 站内信写进去多少
	Sent  int // 至少有一个外发渠道发成功的客户数
}

// Broadcast 把同一条通知发给一批客户（如故障公告）。n 里的 TenantID 不用填。
//
// 先把所有人的站内信写完再发邮件短信：外发一个客户可能要几秒，几百个客户要发很久，
// 中途重启的话外发会断，站内信不能跟着断。运营渠道（钉钉 / 企微 / Webhook）只发一次，不按客户数刷屏。
// 收件人由 contacts 决定，调用方不要先按「有没有联系邮箱」筛客户。
func Broadcast(ctx context.Context, tenantIDs []int64, n Notice) BroadcastResult {
	res := BroadcastResult{Total: len(tenantIDs)}
	for _, id := range tenantIDs {
		m := n
		m.TenantID = id
		if ok, _ := writeInbox(ctx, &m, LoadPrefs(ctx, id)); ok {
			res.Inbox++
		}
	}
	hlog.CtxInfof(ctx, "notify: broadcast %s: 应通知 %d 个客户，站内信写了 %d 条", n.Event, res.Total, res.Inbox)

	ops := n
	ops.TenantID, ops.SkipCustomer = 0, true
	Dispatch(ctx, &ops)

	customerChannels := false
	for _, ch := range enabledChannels(n.Channels) {
		customerChannels = customerChannels || !IsOpsChannel(ch.Manifest().Name)
	}
	if !customerChannels {
		return res
	}
	for i, id := range tenantIDs {
		if i > 0 && i%broadcastBatch == 0 {
			hlog.CtxInfof(ctx, "notify: broadcast %s: 外发进度 %d/%d，发成功 %d", n.Event, i, res.Total, res.Sent)
			select {
			case <-ctx.Done():
				return res
			case <-time.After(broadcastPause):
			}
		}
		m := n
		m.TenantID, m.SkipInbox, m.SkipOps = id, true, true
		if Dispatch(ctx, &m) {
			res.Sent++
		}
	}
	hlog.CtxInfof(ctx, "notify: broadcast %s: 外发完成 %d/%d", n.Event, res.Sent, res.Total)
	return res
}
