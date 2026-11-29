package code

// PresetShare 预设分享错误码 140001-140999
const (
	ShareNotFound         = 140001 // 分享记录不存在
	ShareCodeGenFailed    = 140002 // 生成分享码失败
	ShareCreateFailed     = 140003 // 创建分享失败
	ShareUpdateFailed     = 140004 // 更新分享失败
	ShareDeleteFailed     = 140005 // 删除分享失败
	ShareNoPermission     = 140006 // 无权操作该分享
	ShareAlreadyLiked     = 140007 // 已点赞
	ShareNotLiked         = 140008 // 未点赞
	ShareLikeFailed       = 140009 // 点赞失败
	ShareUnlikeFailed     = 140010 // 取消点赞失败
	ShareAlreadyFavorited = 140011 // 已收藏
	ShareNotFavorited     = 140012 // 未收藏
	ShareFavoriteFailed   = 140013 // 收藏失败
	ShareUnfavoriteFailed = 140014 // 取消收藏失败
)
