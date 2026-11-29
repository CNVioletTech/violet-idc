// migrate 是主程序 `smart migrate` 子命令的薄壳，保留给开发流程。
//
//	go run ./tools/migrate
//
// 实体清单取 app.FullMigrationEntities()（服务启动时用的同一份），
// 实现在 internal/cli。
package main

import (
	"os"

	"Printf/backend_template/internal/cli"
)

func main() { os.Exit(cli.Migrate()) }
