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
	"flag"
	"fmt"
	"io"
	"os"

	"Printf/backend_template/internal/bootstrap"
	"Printf/backend_template/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ParseAdminArgs 解析 `smart admin …` 后面的参数，返回要重置的管理员用户名（空 = admin）。
// 两种顺序都接受：`admin reset-password --user 张三`（手册里写的）与 `admin --user 张三 reset-password`。
//
// flag 包遇到第一个非选项参数就停，写在子命令后面的 --user 要接着再解析一次。以前少了这一步：
// `admin reset-password --user 张三` 里的 --user 被悄悄丢掉，重置的是 admin 的密码（2.5.0.5 照手册在真包上跑时发现）。
// 子命令不对、多出认不出的参数一律算用法错误，不猜。
func ParseAdminArgs(args []string) (user string, ok bool) {
	fs := flag.NewFlagSet("admin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	u := fs.String("user", "", "管理员用户名（默认 admin）")
	if fs.Parse(args) != nil || fs.NArg() < 1 || fs.Arg(0) != "reset-password" {
		return "", false
	}
	if fs.Parse(fs.Args()[1:]) != nil || fs.NArg() > 0 {
		return "", false
	}
	return *u, true
}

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
