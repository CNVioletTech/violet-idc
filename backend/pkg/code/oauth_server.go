package code

// OAuthServer 开放平台错误码 31001-31099
const (
	OAuthServerInvalidClient       = 31001 // 无效的客户端
	OAuthServerInvalidRedirectURI  = 31002 // 无效的回调地址
	OAuthServerInvalidScope        = 31003 // 无效的权限范围
	OAuthServerInvalidCode         = 31004 // 无效的授权码
	OAuthServerCodeExpired         = 31005 // 授权码已过期
	OAuthServerCodeUsed            = 31006 // 授权码已使用
	OAuthServerInvalidGrantType    = 31007 // 不支持的授权类型
	OAuthServerInvalidClientSecret = 31008 // 客户端密钥错误
	OAuthServerPKCERequired        = 31009 // 需要PKCE验证
	OAuthServerPKCEFailed          = 31010 // PKCE验证失败
	OAuthServerAppDisabled         = 31011 // 应用已被禁用
	OAuthServerAppNotFound         = 31012 // 应用不存在
	OAuthServerAppCreateFailed     = 31013 // 创建应用失败
	OAuthServerAppUpdateFailed     = 31014 // 更新应用失败
	OAuthServerAppDeleteFailed     = 31015 // 删除应用失败
	OAuthServerTokenRevoked        = 31016 // 令牌已被撤销
	OAuthServerTokenExpired        = 31017 // 令牌已过期
	OAuthServerRefreshTokenInvalid = 31018 // 无效的刷新令牌
	OAuthServerAccessDenied        = 31019 // 用户拒绝授权
	OAuthServerAppCreateSuccess    = 31020 // 应用创建成功
	OAuthServerAppUpdateSuccess    = 31021 // 应用更新成功
	OAuthServerAppDeleteSuccess    = 31022 // 应用删除成功
	OAuthServerSecretResetSuccess  = 31023 // 密钥重置成功
	OAuthServerTokenRevokeSuccess  = 31024 // 令牌撤销成功
	OAuthServerNotOwner            = 31025 // 无权操作此应用
	OAuthServerCodeCreateFailed    = 31026 // 授权码创建失败
)
