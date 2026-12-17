package seedmenu

// commercial 访问密钥放开、客户自助实例过户（internal/app/commercial_modules.go；commercial 是历史叫法）。
// 单独一个文件、在 init 里并进 optionalMenus，跟着这两个模块走。
var commercial = []Menu{
	{Title: "访问密钥-查看", Path: "/api/v1/admin/access-keys", Authority: "admin:access-keys:get"},
	{Title: "访问密钥-操作记录", Path: "/api/v1/admin/access-keys/logs", Authority: "admin:access-keys:logs:get"},
	{Title: "访问密钥-查看设置", Path: "/api/v1/admin/access-keys/settings", Authority: "admin:access-keys:settings:get"},
	{Title: "访问密钥-修改设置", Path: "/api/v1/admin/access-keys/settings", Authority: "admin:access-keys:settings:put"},
	{Title: "访问密钥-启用", Path: "/api/v1/admin/access-keys/:id/enable", Authority: "admin:access-keys::enable:post"},
	{Title: "访问密钥-停用", Path: "/api/v1/admin/access-keys/:id/disable", Authority: "admin:access-keys::disable:post"},
	{Title: "实例过户-记录", Path: "/api/v1/admin/instance-transfers", Authority: "admin:instance-transfers:get"},
	{Title: "实例过户-详情", Path: "/api/v1/admin/instance-transfers/:id", Authority: "admin:instance-transfers::get"},
	{Title: "实例过户-强制取消", Path: "/api/v1/admin/instance-transfers/:id/cancel", Authority: "admin:instance-transfers::cancel:post"},
	{Title: "实例过户-查看设置", Path: "/api/v1/admin/instance-transfers/settings", Authority: "admin:instance-transfers:settings:get"},
	{Title: "实例过户-修改设置", Path: "/api/v1/admin/instance-transfers/settings", Authority: "admin:instance-transfers:settings:put"},
}

func init() { optionalMenus = append(optionalMenus, commercial...) }
