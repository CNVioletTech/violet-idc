package code

// Fapiao 发票错误码 66100-66199
const (
	FapiaoSuccess            = 66100 // 发票操作成功
	FapiaoTitleNotFound      = 66101 // 发票抬头不存在
	FapiaoTitleCreateFailed  = 66102 // 创建发票抬头失败
	FapiaoTitleUpdateFailed  = 66103 // 更新发票抬头失败
	FapiaoTitleDeleteFailed  = 66104 // 删除发票抬头失败
	FapiaoTitleTaxNoRequired = 66105 // 企业抬头须填写税号

	FapiaoRequestNotFound     = 66110 // 开票申请不存在
	FapiaoRequestCreateFailed = 66111 // 提交开票申请失败
	FapiaoInvoiceNotFound     = 66112 // 账单不存在
	FapiaoInvoiceNotPaid      = 66113 // 账单未支付，不能开票
	FapiaoAlreadyRequested    = 66114 // 该账单已有开票申请
	FapiaoNotPending          = 66115 // 申请不是待开票状态
	FapiaoIssueFailed         = 66116 // 开票失败
	FapiaoIssueInfoRequired   = 66117 // 请填写电子发票地址或快递信息
	FapiaoFileURLInvalid      = 66118 // 发票文件地址不正确：只支持 http / https 开头、带域名的完整地址

	FapiaoUserIdentityMissing = 66190 // 用户身份缺失
)
