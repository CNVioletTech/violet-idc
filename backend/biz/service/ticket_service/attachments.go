package ticket_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/pkg/code"
)

// prepareAttachments 解析并校验 attachments 字段（新建工单 / 回复共用）。
//
//   - 新格式（附件 ID 数组的 JSON 串，见 ticketattach_service）：校验数量、存在、未被使用、
//     是这个人自己传的；返回待绑定的 ID 与写进回复行的展示快照。任何一项不对整条请求失败——
//     用户以为附件发出去了、其实没有，比报错更糟；
//   - 老格式（[{name,url,size}]）：沿用 attachmentsToAny 的校验，ids 为空。
func prepareAttachments(ctx context.Context, up ticketattach_service.Uploader, raw string) ([]int64, any, int) {
	ids, isNew, ok := ticketattach_service.ParseIDs(raw)
	if !isNew {
		return nil, attachmentsToAny(raw), code.TicketSuccess
	}
	if !ok {
		return nil, nil, code.TicketAttachmentInvalid
	}
	metas, ret := ticketattach_service.Claim(ctx, up, ids)
	if ret != code.Success {
		return nil, nil, ret
	}
	return ids, ticketattach_service.Snapshot(metas), code.TicketSuccess
}

// fillBodyAttachments 工单详情补上正文附件（回复的附件在回复行的快照里）。
func fillBodyAttachments(ctx context.Context, info *ticket.TicketInfo) {
	if info == nil || info.Id <= 0 {
		return
	}
	info.Attachments = ticketattach_service.JSON(ticketattach_service.ForTicket(ctx, info.Id)[0])
}
