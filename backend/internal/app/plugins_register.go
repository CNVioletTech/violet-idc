package app

// 通过 blank import 触发各插件包的 init() 自注册。
// 新增插件时在此加一行 import 即可（编译期注册，见 docs/platform-architecture-v4.md 5.3）。
import (
	_ "Printf/backend_template/plugins/captcha"
	_ "Printf/backend_template/plugins/notification"
	_ "Printf/backend_template/plugins/payment"
	_ "Printf/backend_template/plugins/provisioner"
)
