package code

// Domain 域名业务错误码 72000-72399。成功一律回 Success(10000)。
//
// 文案在 pkg/i18n/locales/{zh,en}.json；前端按码分支的几条（需要人机验证、
// 没有审核通过的模板、需要确认证件外发）在 docs/domain-api.md 里有专门说明。
const (
	// ---- 通用 / 查询 72000-72019 ----
	DomainNotEnabled        = 72001 // 域名业务未启用（没有已启用的注册商插件）
	DomainInvalidName       = 72002 // 域名格式不正确
	DomainSuffixUnsupported = 72003 // 不支持该后缀
	DomainTooManyNames      = 72004 // 一次查询的域名太多
	DomainCaptchaRequired   = 72005 // 需要人机验证（data.captcha 是验证码前端参数）
	DomainRateLimited       = 72006 // 查询太频繁
	DomainCheckFailed       = 72007 // 查询失败（上游不可用）
	DomainNotAvailable      = 72008 // 域名不可注册
	DomainInvalidYears      = 72009 // 年限不合法
	DomainInvalidRequest    = 72010 // 参数不正确（data.error 是原因）

	// ---- 信息模板与实名 72020-72039 ----
	DomainNoApprovedContact   = 72020 // 没有审核通过的信息模板（结算拦截，域名行留在车里）
	DomainContactNotApproved  = 72021 // 所选模板在该注册商未通过实名审核
	DomainContactNotFound     = 72022 // 信息模板不存在
	DomainContactInvalid      = 72023 // 模板资料不完整或格式不对
	DomainContactInUse        = 72024 // 模板正在被域名使用，不能删除
	DomainContactLocked       = 72025 // 已提交过实名的模板，持有人与证件不能再改
	DomainContactSubmitFailed = 72026 // 提交实名失败
	DomainDocumentInvalid     = 72027 // 证件照不合格（类型 / 大小）
	DomainContactRequired     = 72028 // 结算缺少持有人模板

	// ---- 结算 / 下单 72040-72059 ----
	DomainNameServersInvalid = 72040 // DNS 服务器不合法（2–8 个主机名）
	DomainAuthCodeRequired   = 72041 // 转入缺少转移码
	DomainAlreadyOwned       = 72042 // 域名已在平台上 / 有进行中的订单
	DomainOrderFailed        = 72043 // 建单失败
	DomainPriceUnavailable   = 72044 // 该后缀暂未定价 / 已停售

	// ---- 域名操作 72060-72099 ----
	DomainNotFound           = 72060 // 域名不存在
	DomainStatusInvalid      = 72061 // 当前状态不能执行该操作
	DomainFeatureUnsupported = 72062 // 注册商不支持该功能
	DomainOperationFailed    = 72063 // 上游操作失败（data.error 是上游原话）
	DomainTaskBusy           = 72064 // 已有同类任务在处理
	DomainRecordInvalid      = 72065 // 解析记录不合法

	// ---- 任务 / 管理端 72100-72149 ----
	DomainTaskNotFound      = 72100 // 任务不存在
	DomainTaskNotRetryable  = 72101 // 任务当前状态不能重试 / 取消
	DomainSuffixNotFound    = 72110 // 后缀不存在
	DomainPriceInvalid      = 72111 // 价格或加价规则不合法
	DomainSyncFailed        = 72112 // 同步失败（data.error 是上游原话）
	DomainRegistrarNotFound = 72113 // 注册商插件不存在、未启用，或授权不可用
	DomainConsentRequired   = 72114 // 外部注册商插件启用前须确认「证件会发到该插件服务器」
	DomainSaveFailed        = 72115 // 保存失败
)
