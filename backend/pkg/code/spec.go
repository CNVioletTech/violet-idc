package code

// Spec 规格管理错误码 60200-60299
const (
	SpecSuccess = 60200 // 规格操作成功

	// 规格模板 60201-60249
	SpecTemplateNotFound       = 60201 // 规格模板不存在
	SpecTemplateCreateFailed   = 60202 // 创建规格模板失败
	SpecTemplateUpdateFailed   = 60203 // 更新规格模板失败
	SpecTemplateDeleteFailed   = 60204 // 删除规格模板失败
	SpecTemplateInvalidStatus  = 60205 // 规格模板状态异常
	SpecTemplateAlreadyExists  = 60206 // 规格模板已存在
	SpecTemplateInvalidProduct = 60207 // 规格模板关联的商品无效
	SpecTemplateInvalidInput   = 60208 // 规格模板入参无效

	// 规格选项 60250-60299
	SpecOptionNotFound        = 60250 // 规格选项不存在
	SpecOptionCreateFailed    = 60251 // 创建规格选项失败
	SpecOptionUpdateFailed    = 60252 // 更新规格选项失败
	SpecOptionDeleteFailed    = 60253 // 删除规格选项失败
	SpecOptionInvalidStatus   = 60254 // 规格选项状态异常
	SpecOptionAlreadyExists   = 60255 // 规格选项已存在
	SpecOptionInvalidInput    = 60256 // 规格选项入参无效
	SpecOptionBatchSaveFailed = 60257 // 批量保存规格选项失败
)
