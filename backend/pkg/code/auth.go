package code

// Auth 认证授权错误码 30001-30999
const (
	Unauthorized         = 30001 // 未授权，请先登录
	TokenExpired         = 30002 // 登录已过期
	TokenInvalid         = 30003 // 无效的访问令牌
	PermissionDenied     = 30004 // 权限不足
	InvalidCredentials   = 30005 // 用户名或密码错误
	AccountDisabled      = 30006 // 账号已被禁用
	AccountNotFound      = 30007 // 账号不存在
	PasswordIncorrect    = 30008 // 密码错误
	PasswordTooWeak      = 30009 // 密码强度不足
	OldPasswordIncorrect = 30010 // 原密码错误
	LoginSuccess         = 30011 // 登录成功
	LogoutSuccess        = 30012 // 登出成功
	RegisterSuccess      = 30013 // 注册成功
	PasswordChanged      = 30014 // 密码修改成功
	TokenGenerateFailed  = 30015 // 生成令牌失败
	PasswordHashFailed   = 30016 // 密码加密失败
	CreateUserFailed     = 30017 // 创建用户失败
)

// OAuth 第三方认证错误码 30018-30099
const (
	OAuthProviderNotFound    = 30018 // 不支持的OAuth提供商
	OAuthGetUserInfoFailed   = 30019 // 获取OAuth用户信息失败
	OAuthBindingFailed       = 30020 // OAuth绑定失败
	OAuthProviderDisabled    = 30021 // OAuth提供商未启用
	OAuthInvalidState        = 30022 // 无效的OAuth state参数
	OAuthMissingRedirect     = 30023 // 缺少重定向地址
	OAuthInvalidCode         = 30037 // 无效的OAuth授权码
	UsernameExists           = 30024 // 用户名已存在
	TokenRefreshed           = 30025 // 令牌刷新成功
	LoginValuesMissing       = 30026 // 缺少用户名或密码
	OAuthGenerateNonceFailed = 30038 // 生成OAuth nonce失败
	OAuthMarshalStateFailed  = 30039 // 序列化OAuth state失败
	OAuthGetAuthURLFailed    = 30040 // 获取OAuth授权URL失败
)

// Admin 管理员认证错误码 30027-30099
const (
	AdminLoginFailed        = 30027 // 管理员登录失败
	AdminNotFound           = 30028 // 管理员不存在
	AdminAccountLocked      = 30029 // 管理员账号已锁定
	AdminAccountDisabled    = 30030 // 管理员账号已禁用
	AdminInvalidStatus      = 30031 // 管理员状态异常
	AdminPasswordExpired    = 30032 // 管理员密码已过期
	AdminTotpRequired       = 30033 // 需要TOTP验证码
	AdminTotpInvalid        = 30034 // TOTP验证码错误
	AdminTotpAlreadyBound   = 30035 // TOTP已绑定
	AdminCannotDeleteSelf   = 30036 // 不能删除自己的账号
	AdminTotpGenerateFailed = 30041 // TOTP生成失败
	// AdminSelfPasswordDisabled 管理员自助改密被后台关掉了。
	// 号段接在「登录注册扩展」那段（30050-30079）后面：Admin 这段
	// 声明的 30027-30099 与它是重叠的，取号只能看实际用没用过。
	AdminSelfPasswordDisabled = 30067 // 管理员自助改密码已关闭
)

// 登录注册扩展（邮箱/手机号验证码登录、强制绑定、验证码）30050-30079
const (
	VerifyCodeSent               = 30050 // 验证码已发送
	VerifyCodeTooFrequent        = 30051 // 发送过于频繁，请稍后再试
	VerifyCodeDailyLimit         = 30052 // 今日发送次数已达上限
	VerifyCodeInvalid            = 30053 // 验证码错误或已过期
	VerifyCodeChannelUnavailable = 30054 // 该验证方式暂不可用（渠道未启用）
	InvalidEmailFormat           = 30055 // 邮箱格式不正确
	InvalidPhoneFormat           = 30056 // 手机号格式不正确
	EmailAlreadyBound            = 30057 // 该邮箱已被其他账号绑定
	PhoneAlreadyBound            = 30058 // 该手机号已被其他账号绑定
	RegisterDisabled             = 30059 // 当前未开放注册
	RegisterContactRequired      = 30060 // 注册需要绑定邮箱或手机号
	LoginMethodDisabled          = 30061 // 该登录方式未开启
	ContactNotBound              = 30062 // 该邮箱/手机号未绑定任何账号
	VerifyCodeSendFailed         = 30063 // 验证码发送失败
	ContactBindSuccess           = 30064 // 绑定成功
	AgreementRequired            = 30065 // 请先阅读并同意用户协议
	PasswordResetSuccess         = 30066 // 密码已重置，请使用新密码登录
	// 验证码登录自动注册时，手机号 / 邮箱被一个已注销（软删）的账号占着：
	// users 上的唯一索引不区分软删，新账号建不出来，只能人工处理。
	PhoneAccountDeactivated = 30068 // 该手机号关联的账号已注销，请联系客服
	EmailAccountDeactivated = 30069 // 该邮箱关联的账号已注销，请联系客服
	// 无密码账号（验证码 / 第三方注册）自助设置登录密码
	PasswordAlreadySet         = 30070 // 已设置过登录密码，请使用「修改密码」
	PasswordNotSet             = 30071 // 还没有设置登录密码
	ContactRequiredForPassword = 30072 // 请先绑定手机号或邮箱
	PasswordSetSuccess         = 30073 // 登录密码已设置
	// 后台管理员、角色的管理范围
	AdminBeyondOwnScope    = 30074 // 只能管理权限不超过自己的管理员和角色
	OwnRoleNotEditable     = 30075 // 不能改自己所在的角色
	SuperAdminCodeReserved = 30076 // super_admin 是超管角色的固定编码，不能新建、改名、删除
	LastSuperAdminRequired = 30077 // 至少要保留一个启用的超级管理员
	// 请求自报的身份（X-Smart-Actor）和 Cookie 里登录着的人不是同一个：这个浏览器已经换了账号登录。
	// 配 HTTP 409，不是登录过期（401），页面收到后整页重进，不去清登录状态。
	ActorMismatch = 30078 // 这个浏览器已换成另一个账号登录
)
