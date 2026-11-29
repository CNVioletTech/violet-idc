package code

// ExtPlugin 进程外插件错误码 71400-71499
const (
	ExtPluginUnreachable      = 71401 // 插件服务不可达
	ExtPluginManifestInvalid  = 71402 // 插件清单不合法
	ExtPluginContractMismatch = 71403 // 插件契约版本不匹配
	ExtPluginNameTaken        = 71404 // 插件标识已被内置插件或另一外部插件占用
	ExtPluginNotFound         = 71405 // 外部插件不存在
	ExtPluginInsecureURL      = 71406 // 生产环境插件地址必须是 https
	ExtPluginSaveFailed       = 71407 // 外部插件保存失败
)

// WasmPlugin WASM 插件错误码 71411-71429
const (
	WasmPluginInvalid      = 71411 // 不是合法的 WASM 插件
	WasmPluginUnsigned     = 71412 // 插件包未签名或签名无效
	WasmPluginNotFound     = 71413 // WASM 插件不存在
	WasmPluginSaveFailed   = 71414 // WASM 插件保存失败
	WasmPluginMarketFailed = 71415 // 从插件市场获取失败
	WasmPluginTooLarge     = 71416 // 插件文件过大
	WasmPluginNameTaken    = 71417 // 插件标识已被占用
)
