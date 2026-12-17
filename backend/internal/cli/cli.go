// Package cli 主程序的子命令实现。
//
// 这些能力原先是三个独立的二进制（tools/migrate、tools/seed、tools/envcheck），
// 随镜像一起进生产容器。装在宝塔这类面板上时，"再去跑另一个可执行文件"
// 这一步既没有地方跑，也没人知道该跑哪个 —— 交付物应该只有一个文件。
//
// 现在它们是主程序的子命令：
//
//	smart              起服务（无子命令，与改造前一致）
//	smart migrate      只建表/改表然后退出
//	smart seed         初始化空系统（权限点 + 超管），--demo 另带演示数据
//	smart envcheck 文件 校验配置文件里的变量名
//	smart --version    版本号（在线更新替换二进制前的自检走这条路，不能改）
//
// tools/ 下仍保留同名薄壳，Makefile 与开发流程照旧 go run ./tools/seed。
package cli

import (
	"context"
	"fmt"
	"log"
	"os"

	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/internal/app"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrate 只跑数据库迁移然后退出，返回进程退出码。
//
// 实体清单直接取 app.FullMigrationEntities()（服务启动时用的同一份）。
// 原先 tools/migrate 手抄了一份 56 个实体的清单，加了新表要记得同步两处，
// 而"忘了同步"的症状是迁移工具跑完了、表却少一张。
//
// 走连接串而不是 globals.Init()：库还不存在时也要能跑
// （EnsureDatabase 会先 CREATE DATABASE），而 globals 建连接池的前提是库已经在。
func Migrate() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取配置失败: %v\n", err)
		return 1
	}
	if cfg.Database.URL == "" {
		fmt.Fprintln(os.Stderr, "APP_DATABASE_URL 未设置")
		return 1
	}

	ctx := context.Background()
	log.Println("开始执行数据库迁移...")
	if err := migrate.RunMigration(ctx, cfg.Database.URL, migrate.RunMigrationOptions{
		Entities:       app.FullMigrationEntities(),
		EnsureDatabase: true,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "迁移失败: %v\n", err)
		return 1
	}

	// 存量库的遗留对象清理（自动迁移只做加法，废弃约束要在这里兜底删），
	// 以及 updated_at 触发器的装载 —— 见 globals/migrate.go 的 RunLegacyFixups。
	pool, err := pgxpool.New(ctx, cfg.Database.URL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "连接数据库失败: %v\n", err)
		return 1
	}
	defer pool.Close()
	if err := globals.RunLegacyFixups(ctx, pool); err != nil {
		fmt.Fprintf(os.Stderr, "历史遗留清理失败: %v\n", err)
		return 1
	}
	// 推广返佣出厂默认关（主人 Q78）：服务启动时也会做，这里先做掉，迁移日志里看得到结果
	if did, err := referral_service.EnsureDefaultOff(ctx, pool); err != nil {
		fmt.Fprintf(os.Stderr, "推广返佣默认关失败: %v\n", err)
		return 1
	} else if did != "" {
		log.Println(did)
	}
	log.Println("数据库迁移完成")
	return 0
}
