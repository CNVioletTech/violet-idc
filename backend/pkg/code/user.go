package code

// User 用户相关错误码 40001-40999
const (
	UserNotFound      = 40001 // 用户不存在
	UserAlreadyExists = 40002 // 用户已存在
	UserCreated       = 40003 // 用户创建成功
	UserUpdated       = 40004 // 用户信息更新成功
	UserDeleted       = 40005 // 用户删除成功
	ProfileUpdated    = 40006 // 个人资料更新成功
	AvatarUploaded    = 40007 // 头像上传成功
	EmailVerified     = 40008 // 邮箱验证成功
	PhoneVerified     = 40009 // 手机号验证成功
	NicknameChanged   = 40010 // 昵称修改成功
	AccountDeleted    = 40011 // 账号注销成功
)
