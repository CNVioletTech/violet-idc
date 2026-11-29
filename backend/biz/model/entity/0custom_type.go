package entity

// MenuInfo 菜单信息
type MenuInfo struct {
	Id         int64       `json:"menuId"`
	ParentId   int64       `json:"parentId"`
	Title      string      `json:"title"`
	Path       string      `json:"path"`
	Component  string      `json:"component"`
	MenuType   int32       `json:"menuType"`
	SortNumber int32       `json:"sortNumber"`
	Authority  string      `json:"authority"`
	Icon       string      `json:"icon"`
	Hide       bool        `json:"hide"`
	Meta       string      `json:"meta"`
	Deleted    bool        `json:"deleted"`
	TenantId   int64       `json:"tenantId"`
	Children   []*MenuInfo `json:"children"`

	// Checked 三态，语义由 roles.menu 快照决定：
	//   nil   —— 老快照没有这个字段，整行存在即代表已授权（seed 写的就是这种）
	//   true  —— 已授权
	//   false —— 未授权（历史脏数据；读取侧必须跳过，见 collectAuthorities）
	// 新写入的快照只包含已授权行，不会再出现 false。
	Checked *bool `json:"checked,omitempty"`
}
