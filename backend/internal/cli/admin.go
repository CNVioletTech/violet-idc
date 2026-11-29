// 管理员账号维护（smart admin …）。
//
//	smart admin reset-password              把 admin 的密码换成一个新的随机值并打印
//	smart admin reset-password --user 张三   指定别的管理员
//
// 给"所有管理员都进不去了"这种情况用：忘了首次安装时打印的密码、
// 又没有第二个管理员能帮忙重置。能跑这条命令的人已经拿着配置文件和数据库口令，
// 重置一个后台密码不会多出任何风险。
package cli

import (
	"context"
	"fmt"
	"os"

	"Printf/backend_template/internal/bootstrap"
	"Printf/backend_template/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AdminResetPassword 重置管理员密码，返回进程退出码。
func AdminResetPassword(username string) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取配置失败: %v\n", err)
		return 1
	}
	if username == "" {
		username = bootstrap.AdminUsername
	}
	ctx := context.Background()
	// 只需要一个连接，不走 globals.Init()：那会把缓存、存储、定时任务整套拉起来
	pool, err := pgxpool.New(ctx, cfg.Database.URL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "连接数据库失败: %v\n", err)
		return 1
	}
	defer pool.Close()

	plain, err := bootstrap.ResetAdminPassword(ctx, pool, username)
	if plain == "" {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 1
	}
	fmt.Println("========================================")
	fmt.Printf("  管理员 %s 的密码已重置（只显示这一次）：\n\n", username)
	fmt.Printf("  %s\n\n", plain)
	fmt.Println("  登录后请立即修改。后台入口码没有变。")
	fmt.Println("========================================")
	if err != nil {
		fmt.Fprintf(os.Stderr, "提醒: %v\n", err)
	}
	return 0
}
