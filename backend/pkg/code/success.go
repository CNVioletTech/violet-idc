package code

// successCodes 全部业务成功码注册表（由各模块 *Success 常量组成）。
// 计费域等 handler 统一走 utils.Ok 返回业务码，响应层据此判定 success 字段。
// 新增模块的成功码务必在此登记（多数以 Success 结尾，但不以此命名的成功码同样要登记）。
var successCodes = map[int]struct{}{
	AISuccess:                     {},
	AdjustSuccess:                 {},
	AssetSuccess:                  {},
	BatchCreateSuccess:            {},
	BillingSuccess:                {},
	CacheClearSuccess:             {},
	CaptchaGenerateSuccess:        {},
	CaptchaVerifySuccess:          {},
	CartSuccess:                   {},
	ChannelSuccess:                {},
	CouponSuccess:                 {},
	CrmSuccess:                    {},
	MigrationSuccess:              {},
	FapiaoSuccess:                 {},
	CreateSuccess:                 {},
	DeleteSuccess:                 {},
	EmailSendSuccess:              {},
	FileDeleteSuccess:             {},
	FileUploadSuccess:             {},
	HealthSuccess:                 {},
	InsightSuccess:                {},
	LoginSuccess:                  {},
	VerifyCodeSent:                {},
	ContactBindSuccess:            {},
	PasswordResetSuccess:          {},
	PasswordSetSuccess:            {},
	MembershipSuccess:             {},
	LogoutSuccess:                 {},
	OAuthServerAppCreateSuccess:   {},
	OAuthServerAppDeleteSuccess:   {},
	OAuthServerAppUpdateSuccess:   {},
	OAuthServerSecretResetSuccess: {},
	OAuthServerTokenRevokeSuccess: {},
	OrderSuccess:                  {},
	PasswordChanged:               {},
	PaymentModSuccess:             {},
	PaymentModAlreadyConfirmed:    {},
	PaymentRefundSuccess:          {},
	PaymentSuccess:                {},
	PricingSuccess:                {},
	ProductSuccess:                {},
	QuerySuccess:                  {},
	RechargeSuccess:               {},
	ReferralSuccess:               {},
	ResellerSuccess:               {},
	RefundSuccess:                 {},
	RefundManualPayout:            {}, // 退款已通过，只是钱要管理员自己打
	RegisterSuccess:               {},
	ResourceSuccess:               {},
	SMSSendSuccess:                {},
	ServiceInstanceSuccess:        {},
	SpecSuccess:                   {},
	StatusSuccess:                 {},
	Success:                       {},
	TenantSuccess:                 {},
	// 实名提交成功走的是 TenantRealNameSubmitted 而非 *Success 命名，漏登记会让前端把成功当失败
	TenantRealNameSubmitted: {},
	// 同理：管理端实名审批成功码也不叫 *Success
	TenantRealNameAudited:    {},
	TicketSuccess:            {},
	TransactionRecordSuccess: {},
	UpdateSuccess:            {},
	UsageQuerySuccess:        {},
	UsageReportSuccess:       {},
	UsageSuccess:             {},
	WithdrawSuccess:          {},
}

// IsSuccess 判断业务码是否为成功码（0 与各模块 *Success）。
func IsSuccess(c int) bool {
	if c == 0 {
		return true
	}
	_, ok := successCodes[c]
	return ok
}

// SuccessCodeList 全部成功码（含 0），给 SQL 按「业务码算不算成功」筛选用（= ANY($n)）。
func SuccessCodeList() []int32 {
	out := make([]int32, 0, len(successCodes)+1)
	out = append(out, 0)
	for c := range successCodes {
		out = append(out, int32(c))
	}
	return out
}

// LoggedFailureCode 调用日志里回给前端的业务码：成功码一律回 0，失败原样。
// 调用日志约定「业务码 0 = 成功」；修正之前落库的行里还有各模块的成功码（60500 等），读出时归一。
func LoggedFailureCode(c int32) int32 {
	if IsSuccess(int(c)) {
		return 0
	}
	return c
}
