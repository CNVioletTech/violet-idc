package code

// Tenant 租户错误码 60010-60099
// 注意: 60001-60008 已被通用文件操作使用 (common.go), 故 tenant 从 60010 开始
const (
	TenantSuccess        = 60010 // 操作成功
	TenantCreateFailed   = 60011 // 创建租户失败
	TenantUpdateFailed   = 60012 // 更新租户失败
	TenantDeleteFailed   = 60013 // 删除租户失败
	TenantNotFound       = 60014 // 租户不存在
	TenantAlreadyExists  = 60015 // 租户已存在
	TenantInvalidStatus  = 60016 // 租户状态异常
	TenantFrozen         = 60017 // 租户已被冻结
	TenantClosed         = 60018 // 租户已注销
	TenantFreezeFailed   = 60019 // 冻结租户失败
	TenantUnfreezeFailed = 60020 // 解冻租户失败

	// 实名认证
	TenantRealNameSubmitted          = 60030 // 实名信息已提交
	TenantRealNameSubmitFailed       = 60031 // 实名信息提交失败
	TenantRealNameAlreadyDone        = 60032 // 实名认证已完成
	TenantRealNameInReview           = 60033 // 实名审核中
	TenantRealNameInvalidType        = 60034 // 无效的租户类型
	TenantRealNameMissField          = 60035 // 缺少必填字段
	TenantRealNameEnterpriseRequired = 60036 // 企业认证缺少公司信息

	// 实名认证 —— 渠道插件与管理端审批
	TenantRealNamePluginDisabled = 60037 // 平台未启用在线实名认证渠道
	TenantRealNameCertifyFailed  = 60038 // 发起实名核验失败
	TenantRealNameQueryFailed    = 60039 // 查询实名核验结果失败
	TenantRealNameNoPending      = 60040 // 没有进行中的实名核验
	TenantRealNameInvalidCert    = 60041 // 姓名或证件号格式不正确
	TenantRealNameNotInReview    = 60042 // 该租户当前不处于审核中状态
	TenantRealNameRejectReason   = 60043 // 请填写驳回理由
	TenantRealNameAuditFailed    = 60044 // 实名审批失败
	TenantRealNameAudited        = 60045 // 实名审批完成
	// TenantRealNameInsufficientBalance 余额不足以支付在线核验服务费。
	// 返回这个码时后端**没有**调用渠道 initialize，平台未产生成本。
	TenantRealNameInsufficientBalance = 60046
	// TenantRealNameUnknownProvider 请求指定的实名渠道不存在或已被停用。
	// 与 TenantRealNamePluginDisabled（一家都没开）区分：这条要让前端重拉
	// providers 列表，那条要引导走人工审批。
	TenantRealNameUnknownProvider = 60047
	// TenantRealNameCipherUnavailable 证件号加解密未配置（APP_SECURITY_REAL_KYC_*）。
	// 发起核验时会撞上：全量证件号必须加密留存，存不了就不发起。
	TenantRealNameCipherUnavailable = 60048
	// TenantRealNameVerificationNotFound 核验单不存在（管理端调证用）。
	TenantRealNameVerificationNotFound = 60049
	// TenantRealNameFullCertUnavailable 该核验单未留存全量证件号
	// （本功能上线前的历史记录，或人工审批流水）。不是错误，是解释。
	TenantRealNameFullCertUnavailable = 60051
	// TenantRealNameFullCertFailed 查看完整证件信息失败（兜底）。
	TenantRealNameFullCertFailed = 60052

	// 实名认证 —— 后台手工设置实名状态（两版都有，见 tenant_service/real_name_status.go）
	TenantRealNameStatusInvalid      = 60053 // 只能设为已实名（1）或未实名（0）
	TenantRealNameReasonRequired     = 60054 // 请填写设置原因
	TenantRealNameStatusUnchanged    = 60055 // 实名状态没有变化
	TenantRealNameStatusUseDedicated = 60056 // 通用更新接口不能改实名状态，要走「设置实名状态」
	TenantRealNameStatusSetFailed    = 60057 // 设置实名状态失败
	TenantRealNameReasonTooLong      = 60058 // 原因太长

	// 客户自己改联系方式：新的邮箱 / 手机要先收验证码（见 tenant_service/contact_change.go）
	TenantContactEmailNeedCode = 60059 // 联系邮箱要验证码
	TenantContactPhoneNeedCode = 60060 // 联系电话要验证码

	// 用户身份
	TenantUserIdentityMissing = 60050 // 用户身份缺失
)
