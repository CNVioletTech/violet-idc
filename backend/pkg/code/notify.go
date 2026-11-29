package code

// Email 邮件服务错误码 160001-160999
const (
	EmailSendSuccess        = 160001 // 邮件发送成功
	EmailSendFailed         = 160002 // 邮件发送失败
	EmailInvalidRecipient   = 160003 // 收件人地址无效
	EmailVerificationSent   = 160004 // 验证邮件已发送
	EmailVerificationFailed = 160005 // 邮件验证失败
)

// SMS 短信服务错误码 90001-90999
const (
	SMSSendSuccess     = 90001 // 短信发送成功
	SMSSendFailed      = 90002 // 短信发送失败
	SMSCodeSent        = 90003 // 验证码已发送
	SMSCodeExpired     = 90004 // 验证码已过期
	SMSCodeInvalid     = 90005 // 验证码错误
	SMSTooManyAttempts = 90006 // 验证码错误次数过多
)
