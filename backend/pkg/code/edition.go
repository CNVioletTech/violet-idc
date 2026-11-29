package code

// Edition 社区版 / 商业版与经典版控制台切换错误码 72800-72899
const (
	EditionFeatureUnavailable = 72800 // 社区版没有这个功能
	ConsoleUIInvalid          = 72801 // 控制台版本只能是新版或经典版
	ConsoleUIClassicMissing   = 72802 // 这个安装包没有带经典版控制台
	ConsoleUISaveFailed       = 72803 // 保存控制台版本失败
)
