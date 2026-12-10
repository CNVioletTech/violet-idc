package code

// Product 商品目录模块错误码 60100-60199
//
// 覆盖商品(Product)、商品分类(ProductCategory)、云资源类型(CloudResourceType) 三类实体的统一错误码。
const (
	// ---------- Success ----------

	ProductSuccess = 60100 // 操作成功

	// ---------- Product 商品 ----------

	ProductCreateFailed    = 60101 // 商品创建失败
	ProductUpdateFailed    = 60102 // 商品更新失败
	ProductDeleteFailed    = 60103 // 商品删除失败
	ProductNotFound        = 60104 // 商品不存在
	ProductAlreadyExists   = 60105 // 商品已存在（编码冲突）
	ProductInvalidStatus   = 60106 // 商品状态异常
	ProductOffline         = 60107 // 商品已下架
	ProductInvalidCategory = 60108 // 商品所属分类无效
	ProductInvalidResource = 60109 // 商品关联的云资源类型无效
	ProductResourceLocked  = 60110 // 商品已有实例，只能换到对接模块相同的资源类型
	ProductInUse           = 60111 // 商品还有在用的实例，不能删除（data.in_use_count = 台数）
	ProductNotDeleted      = 60112 // 商品没有被删除，不用恢复
	ProductBatchInvalid    = 60113 // 批量操作没选商品或超过上限

	// ---------- ProductCategory 商品分类 ----------

	ProductCategoryCreateFailed  = 60120 // 商品分类创建失败
	ProductCategoryUpdateFailed  = 60121 // 商品分类更新失败
	ProductCategoryDeleteFailed  = 60122 // 商品分类删除失败
	ProductCategoryNotFound      = 60123 // 商品分类不存在
	ProductCategoryAlreadyExists = 60124 // 商品分类已存在（编码冲突）
	ProductCategoryInvalidParent = 60125 // 商品分类父级无效
	CategoryHasChildren          = 60126 // 商品分类下存在子分类，无法删除
	CategoryHasProducts          = 60127 // 商品分类下存在商品，无法删除
	CategoryCycleDetected        = 60128 // 商品分类树存在循环引用
	CategoryParentNotTopLevel    = 60129 // 上级分类只能是一级分类（最多两级）
	CategoryHasChildrenNoNest    = 60130 // 分类下已有子分类，不能再挂到其它分类下

	// ---------- CloudResourceType 云资源类型 ----------

	CloudResourceTypeCreateFailed  = 60140 // 云资源类型创建失败
	CloudResourceTypeUpdateFailed  = 60141 // 云资源类型更新失败
	CloudResourceTypeDeleteFailed  = 60142 // 云资源类型删除失败
	CloudResourceTypeNotFound      = 60143 // 云资源类型不存在
	CloudResourceTypeAlreadyExists = 60144 // 云资源类型已存在（编码冲突）
	CloudResourceTypeInvalidStatus = 60145 // 云资源类型状态异常
	CloudResourceTypeInUse         = 60146 // 云资源类型仍被商品引用，无法删除
)
