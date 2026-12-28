package code

// Common 通用错误码 10000-10999
const (
	Success             = 10000 // 操作成功
	SystemError         = 10001 // 系统错误
	UnknownError        = 10002 // 未知错误
	InvalidRequest      = 10003 // 请求参数错误
	NotFound            = 10004 // 资源不存在
	Timeout             = 10005 // 请求超时
	ServiceUnavailable  = 10006 // 服务暂时不可用
	MethodNotAllowed    = 10007 // 不支持的请求方法
	RateLimitExceeded   = 10008 // 请求过于频繁
	InvalidJSON         = 10009 // JSON 格式错误
	VersionNotSupported = 10010 // API 版本不支持
	QuerySuccess        = 10011 // 查询成功
	RecordNotFound      = 10012 // 记录不存在
	CreateSuccess       = 10013 // 创建成功
	CreateFailed        = 10014 // 创建失败
	UpdateSuccess       = 10015 // 更新成功
	UpdateFailed        = 10016 // 更新失败
	DeleteSuccess       = 10017 // 删除成功
	DeleteFailed        = 10018 // 删除失败
	BatchCreateSuccess  = 10019 // 批量创建成功
	PartialCreateFailed = 10020 // 部分创建失败
	InternalServerError = 10021 // 服务器内部错误
	ForbiddenAccess     = 10022 // 无权限访问
	// ConfigManagedElsewhere 这个配置项有专门的设置页（本位币、后台入口、更新通道、返佣等），
	// 不能走「系统配置」的通用增删改（2.6.3.1 新增-4）。
	ConfigManagedElsewhere = 10023
	// ReplaceToEmptyNeedsConfirm 整份替换的保存接口：库里原来有、这次交上来是空的，又没带 confirm_empty，
	// 拦下不保存（见 biz/utils/replace_guard.go）。
	ReplaceToEmptyNeedsConfirm = 10024
)

// File 文件操作错误码 60001-60999
const (
	FileUploadSuccess = 60001 // 文件上传成功
	FileUploadFailed  = 60002 // 文件上传失败
	FileDeleteSuccess = 60003 // 文件删除成功
	FileDeleteFailed  = 60004 // 文件删除失败
	FileNotFound      = 60005 // 文件不存在
	FileTooLarge      = 60006 // 文件大小超过限制
	FileInvalidType   = 60007 // 不支持的文件类型
	FileReadFailed    = 60008 // 文件读取失败

	FileImportNoneWritten = 60009 // 数据导入一行都没写进去
)

// Database 数据库操作错误码 50001-50999
const (
	DBConnectionFailed  = 50001 // 数据库连接失败
	DBQueryFailed       = 50002 // 数据查询失败
	DBCreateFailed      = 50003 // 数据创建失败
	DBUpdateFailed      = 50004 // 数据更新失败
	DBDeleteFailed      = 50005 // 数据删除失败
	DBTransactionFailed = 50006 // 事务执行失败
	DBDuplicateKey      = 50007 // 数据已存在，不能重复添加
)

// Captcha 验证码错误码 65001-65999
const (
	CaptchaGenerateSuccess = 65001 // 验证码生成成功
	CaptchaGenerateFailed  = 65002 // 验证码生成失败
	CaptchaVerifySuccess   = 65003 // 验证码验证成功
	CaptchaVerifyFailed    = 65004 // 验证码验证失败
)

// Cache 缓存操作错误码 70001-70999
const (
	CacheSetFailed    = 70001 // 缓存设置失败
	CacheGetFailed    = 70002 // 缓存获取失败
	CacheDeleteFailed = 70003 // 缓存删除失败
	CacheClearSuccess = 70004 // 缓存清除成功
)
