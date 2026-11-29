package code

// Ticket 工单/知识库错误码 66000-66099
const (
	TicketSuccess      = 66000 // 工单操作成功
	TicketCreateFailed = 66001 // 创建工单失败
	TicketUpdateFailed = 66002 // 更新工单失败
	TicketNotFound     = 66003 // 工单不存在
	TicketClosed       = 66004 // 工单已关闭
	TicketNotClosed    = 66005 // 工单尚未关闭
	TicketRated        = 66006 // 工单已评价
	TicketReplyFailed  = 66007 // 回复工单失败
	TicketAssignFailed = 66008 // 分配工单失败

	TicketCategoryNotFound     = 66020 // 工单分类不存在
	TicketCategoryCreateFailed = 66021 // 创建工单分类失败
	TicketCategoryUpdateFailed = 66022 // 更新工单分类失败
	TicketCategoryDeleteFailed = 66023 // 删除工单分类失败

	KbArticleNotFound     = 66040 // 知识库文章不存在
	KbArticleCreateFailed = 66041 // 创建知识库文章失败
	KbArticleUpdateFailed = 66042 // 更新知识库文章失败
	KbArticleDeleteFailed = 66043 // 删除知识库文章失败

	TicketUserIdentityMissing = 66090 // 用户身份缺失
)
