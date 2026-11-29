package code

// TicketAttachment 工单附件错误码 72700-72729
const (
	TicketAttachmentMissing         = 72700 // 请选择文件
	TicketAttachmentTypeInvalid     = 72701 // 不支持的文件类型
	TicketAttachmentTooLarge        = 72702 // 文件超过大小上限
	TicketAttachmentTooMany         = 72703 // 附件数量超过上限
	TicketAttachmentNotFound        = 72704 // 附件不存在
	TicketAttachmentUploadFailed    = 72705 // 上传失败
	TicketAttachmentInvalid         = 72706 // 附件参数不对或已被使用
	TicketAttachmentLinkExpired     = 72707 // 下载链接已失效
	TicketAttachmentReadFailed      = 72708 // 读取附件失败
	TicketAttachmentSettingsInvalid = 72709 // 设置取值不合法
	TicketAttachmentIdentityMissing = 72710 // 用户身份缺失
)
