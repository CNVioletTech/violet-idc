// envcheck 是主程序 `smart envcheck` 子命令的薄壳，保留给开发流程与 CI。
//
//	go run ./tools/envcheck /opt/smart/backend.env
//
// 实现在 internal/cli。
package main

import (
	"os"

	"Printf/backend_template/internal/cli"
)

func main() { os.Exit(cli.EnvCheck(os.Args[1:])) }
