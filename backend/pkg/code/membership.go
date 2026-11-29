package code

// Membership 会员等级错误码 66200-66299
const (
	MembershipSuccess           = 66200 // 会员操作成功
	MembershipLevelNotFound     = 66201 // 会员等级不存在
	MembershipLevelCreateFailed = 66202 // 创建会员等级失败
	MembershipLevelUpdateFailed = 66203 // 更新会员等级失败
	MembershipLevelDeleteFailed = 66204 // 删除会员等级失败
	MembershipLevelDupLevel     = 66205 // 等级数值已存在
	LevelDiscountSaveFailed     = 66206 // 保存等级商品折扣失败
	LevelDiscountLevelNotFound  = 66207 // 等级不存在
	LevelDiscountBadItem        = 66208 // 折扣项不合法

	MembershipUserIdentityMissing = 66290 // 用户身份缺失
)
