package code

// 数据迁移（从魔方财务 / 魔方业务系统备份导入）错误码 71300-71399
const (
	MigrationSuccess          = 71300 // 操作成功
	MigrationJobNotFound      = 71301 // 迁移任务不存在
	MigrationFileInvalid      = 71302 // 备份文件不可读或格式不支持
	MigrationJobBusy          = 71303 // 任务正在执行
	MigrationSystemUnknown    = 71304 // 无法识别来源系统
	MigrationStartFailed      = 71305 // 启动任务失败
	MigrationRollbackFailed   = 71306 // 撤回失败
	MigrationOptionsInvalid   = 71307 // 导入口径参数不合法
	MigrationModuleDisabled   = 71308 // 数据迁移模块未启用
	MigrationSourceDirMissing = 71309 // 备份目录不存在
	MigrationUploadFailed     = 71310 // 上传失败
	MigrationUploadNotFound   = 71311 // 上传会话不存在或已过期
	MigrationUploadOffset     = 71312 // 分片偏移不连续（data.expected_offset 为应续传位置）
)
