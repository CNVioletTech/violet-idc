package code

// ProductLine 产品线配置错误码 72740-72769
const (
	ProductLineNotFound            = 72740 // 产品线不存在
	ProductLineKindInvalid         = 72741 // 面板种类不对
	ProductLineIconInvalid         = 72742 // 图标不对
	ProductLineNameRequired        = 72743 // 请填写名称
	ProductLineFixedUndeletable    = 72744 // 系统自带产品线不能删除
	ProductLineInUse               = 72745 // 还有商品或实例在用
	ProductLineSaveFailed          = 72746 // 保存失败
	ProductLineCodeExists          = 72747 // 编码已存在
	ProductLineProvisionerRequired = 72748 // 请选择对接模块
	ProductLineIdentityMissing     = 72749 // 用户身份缺失
)
