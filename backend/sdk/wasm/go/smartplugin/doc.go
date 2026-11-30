// Package smartplugin 紫薇 IDC 业务管理系统 WASM 插件的 Go SDK。
//
// 把本目录复制进你的模块，用 Go 1.25+ 编译：
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .
//
// 插件只需：声明清单、注册动词处理函数。宿主能力（发 HTTP、日志、小型 KV、时间、随机数）
// 通过本包函数调用，插件本身没有网络与文件系统。契约见 docs/external-plugin-contract.md 的 WASM 一节。
package smartplugin
