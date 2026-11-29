// seed 是主程序 `smart seed` 子命令的薄壳，保留给开发流程（make seed）。
//
//	go run ./tools/seed           # 空系统：权限点 + 超管（随机密码）
//	go run ./tools/seed --demo    # 另带演示用户/租户/商品/优惠券
//
// 实现在 internal/cli，与主程序的子命令、首次启动自动初始化同一份代码。
package main

import (
	"flag"
	"os"

	"Printf/backend_template/internal/cli"
)

func main() {
	demo := flag.Bool("demo", false, "另造演示用户/租户/商品/优惠券（本地开发与前端联调用）")
	minimal := flag.Bool("minimal", false, "已是默认行为，保留以兼容旧脚本")
	iKnow := flag.Bool("i-know", false, "确认要在非 local 环境执行（会改写 RBAC 菜单与超管账号）")
	flag.Parse()
	_ = minimal
	os.Exit(cli.Seed(*demo, *iKnow))
}
