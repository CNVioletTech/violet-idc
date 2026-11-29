// Package buildinfo 编译期注入的版本信息。
package buildinfo

// Version 版本号。发版时注入：
//
//	go build -ldflags "-X Printf/backend_template/internal/buildinfo.Version=1.2.0"
//
// 未注入时为 "dev" —— 在线更新会跳过 dev 版本的升级检查，
// 因为开发机上的二进制本来就不该被自动替换掉。
var Version = "dev"

// Commit Git 提交号，可选。
var Commit = ""

// Name 程序名。--version 输出里带上它，
// 好让人一眼看出手上这个包是不是拿错了产品。
var Name = "smart"
