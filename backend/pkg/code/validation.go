package code

// Validation 参数验证错误码 20001-20999
const (
	ValidateRequired      = 20001 // 字段不能为空
	ValidateInvalidFormat = 20002 // 字段格式不正确
	ValidateTooShort      = 20003 // 字段长度过短
	ValidateTooLong       = 20004 // 字段长度过长
	ValidateOutOfRange    = 20005 // 字段超出范围
	ValidateInvalidEmail  = 20006 // 邮箱格式不正确
	ValidateInvalidPhone  = 20007 // 手机号格式不正确
	ValidateInvalidURL    = 20008 // URL 格式不正确
	ValidateInvalidDate   = 20009 // 日期格式不正确
	ValidateDuplicate     = 20010 // 字段已存在
)
