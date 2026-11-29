package code

// Cart 购物车/增值服务错误码 66700-66799（阶段 C）
const (
	CartSuccess             = 66700 // 购物车操作成功
	CartItemNotFound        = 66701 // 购物车条目不存在
	CartProductNotFound     = 66702 // 商品不存在或已下架
	CartAddFailed           = 66703 // 加入购物车失败
	CartUpdateFailed        = 66704 // 更新购物车失败
	CartEmpty               = 66705 // 购物车为空
	CartCheckoutFailed      = 66706 // 结算失败
	AddonSaveFailed         = 66710 // 保存增值服务失败
	AddonNotFound           = 66711 // 增值服务不存在
	CartExtKindUnsupported  = 66720 // 不支持的购物车条目类型（非商品行的业务未启用）
	CartUserIdentityMissing = 66790 // 用户身份缺失
)
