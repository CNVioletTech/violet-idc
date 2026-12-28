package code

// Mail 企业邮箱业务错误码 72400-72599。成功一律回 Success(10000)（购物车接口沿用 CartSuccess）。
//
// 文案在 pkg/i18n/locales/{zh,en}.json；带原因的失败 message 后面会拼上具体原因（data.error 同一句），
// 前端按码分支的几条见 docs/mail-api.md「错误码」。
const (
	// ---- 通用 / 购买 72400-72419 ----
	MailNotEnabled        = 72401 // 企业邮箱暂未开通（没有可用的服务商或在售版本）
	MailInvalidRequest    = 72402 // 参数不正确
	MailEditionNotFound   = 72403 // 版本不存在或已停售
	MailPriceUnavailable  = 72404 // 该版本暂未定价
	MailInvalidUsers      = 72405 // 用户数不在允许范围
	MailInvalidYears      = 72406 // 年限不正确
	MailInvalidDomain     = 72407 // 域名格式不正确
	MailDomainInUse       = 72408 // 域名已绑定了别的企业邮箱 / 有待支付或处理中的订单
	MailDomainUnavailable = 72409 // 服务商说这个域名不能开通企业邮箱（带原因）
	MailOrderFailed       = 72410 // 建单失败

	// ---- 邮箱操作 72420-72459 ----
	MailNotFound           = 72420 // 邮箱不存在
	MailStatusInvalid      = 72421 // 当前状态不能执行该操作
	MailFeatureUnsupported = 72422 // 服务商不支持该功能
	MailOperationFailed    = 72423 // 上游操作失败（带上游原话）
	MailTaskBusy           = 72424 // 已有同类操作在处理中或待支付
	MailPasswordInvalid    = 72425 // 管理员密码不符合规则
	MailCannotUpgrade      = 72426 // 不能升级到该版本（不能降级）
	MailDomainRequired     = 72427 // 需要先绑定域名
	MailDNSUnavailable     = 72428 // 不能一键添加解析（域名不在本平台 / 注册商不支持解析 / 没用默认 DNS）
	MailExpired            = 72429 // 已过期：先续费再加用户或升级
	MailOrderOutdated      = 72430 // 付款时：开单以后邮箱的用户数、版本或到期日变了，按旧情况算的价不能再付
	MailChangeInProgress   = 72431 // 付款时：同一个邮箱刚付过的另一张变更单还没办完，稍后再付

	// ---- 任务 / 管理端 72500-72549 ----
	MailTaskNotFound     = 72500 // 任务不存在
	MailTaskNotRetryable = 72501 // 任务当前状态不能重试 / 取消
	MailProviderNotFound = 72510 // 邮箱服务商插件不存在、未启用，或授权不可用
	MailSyncFailed       = 72511 // 同步失败（带上游原话）
	MailPriceInvalid     = 72512 // 价格或加价规则不合法
	MailSaveFailed       = 72513 // 保存失败
)
