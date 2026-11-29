package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"Printf/backend_template/internal/app"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/cli"
	"Printf/backend_template/internal/dbprep"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// runCommand 执行一个子命令并返回进程退出码。
func runCommand(name string, args []string) int {
	switch name {
	case "--version", "-v", "version":
		// 第二个字段必须是版本号本身（docker-entrypoint.sh 用 awk '{print $2}' 取）；
		// 社区版在后面跟一个「社区版」，商业版输出与从前一样
		fmt.Printf("%s %s", buildinfo.Name, edition.VersionLabel(buildinfo.Version))
		if buildinfo.Commit != "" {
			fmt.Printf(" (%s)", buildinfo.Commit)
		}
		fmt.Println()
		return 0

	case "migrate":
		return cli.Migrate()

	case "seed":
		fs := flag.NewFlagSet("seed", flag.ExitOnError)
		demo := fs.Bool("demo", false, "另造演示用户/租户/商品/优惠券（本地开发用）")
		fs.Bool("minimal", false, "已是默认行为，保留以兼容旧脚本")
		iKnow := fs.Bool("i-know", false, "确认要在非 local 环境执行（会改写 RBAC 菜单与超管账号）")
		_ = fs.Parse(args)
		return cli.Seed(*demo, *iKnow)

	case "envcheck":
		return cli.EnvCheck(args)

	case "initdb":
		fs := flag.NewFlagSet("initdb", flag.ExitOnError)
		check := fs.Bool("check", false, "只检查不改动")
		dsn := fs.String("dsn", "", "超级用户连接串（不给则用本机的 postgres 用户，需要 root）")
		_ = fs.Parse(args)
		return cli.InitDB(*check, *dsn)

	case "admin":
		fs := flag.NewFlagSet("admin", flag.ExitOnError)
		user := fs.String("user", "", "管理员用户名（默认 admin）")
		_ = fs.Parse(args)
		if fs.NArg() < 1 || fs.Arg(0) != "reset-password" {
			// 参数顺序两种都接受：`admin reset-password --user x` 与 `admin --user x reset-password`
			rest := fs.Args()
			if len(rest) == 0 || rest[0] != "reset-password" {
				fmt.Fprintln(os.Stderr, "用法: admin reset-password [--user 用户名]")
				return 2
			}
		}
		return cli.AdminResetPassword(*user)

	case "backup":
		fs := flag.NewFlagSet("backup", flag.ExitOnError)
		keep := fs.Int("keep", 30, "只保留最近几份备份，0 = 不清理")
		oss := fs.Bool("oss", false, "备份后上传对象存储（需 APP_STORAGE_DRIVER=oss）")
		_ = fs.Parse(args)
		return cli.Backup(*keep, *oss)

	case "plugin-check":
		fs := flag.NewFlagSet("plugin-check", flag.ExitOnError)
		smoke := fs.Bool("smoke", false, "真的调用一遍各动词（支付类会创建测试支付单）")
		jsonOut := fs.Bool("json", false, "只输出 WASM 插件的清单 JSON（发布脚本用）")
		var kvs kvFlags
		fs.Var(&kvs, "config", "冒烟时下发的配置项 key=value，可重复")
		// 参数顺序两种都接受：位置参数在前或在后
		positional, flags := splitPositional(args)
		_ = fs.Parse(flags)
		if len(positional) < 1 || (len(positional) < 2 && !strings.HasSuffix(strings.ToLower(positional[0]), ".wasm")) {
			fmt.Fprintln(os.Stderr, "用法: plugin-check <插件地址> <签名密钥> [--smoke] [--config k=v ...]  或  plugin-check <文件.wasm> [--smoke] [--config k=v ...]")
			return 2
		}
		secret := ""
		if len(positional) > 1 {
			secret = positional[1]
		}
		if *jsonOut {
			return cli.WasmManifestJSON(positional[0])
		}
		return cli.PluginCheck(positional[0], secret, *smoke, kvs.Map())

	case "help", "-h", "--help":
		usage(os.Stdout)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "未知参数 %q\n\n", name)
		usage(os.Stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `%s %s

用法:
  %s                     启动服务（默认）
  %s -c <配置文件>        指定配置文件后启动
  %s migrate             只建表/改表然后退出
  %s seed [--demo]       初始化空系统：权限点 + 超管账号
  %s initdb [--check]    检查数据库是否可用，必要时补建库/补权限
  %s plugin-check <地址> <密钥> | <文件.wasm> [--smoke]  自检外部插件服务或 WASM 插件（清单/健康/签名/重放/冒烟）
  %s envcheck <配置文件>  校验配置文件里的变量名有没有写错
  %s backup [--keep 30]  备份数据库到数据目录的 storage/backups
  %s admin reset-password 重置管理员密码（忘了首次安装打印的密码时用）
  %s --version           版本号

配置从可执行文件同目录的 smart.conf 读取，也可以用 APP_CONFIG_FILE 指定别的路径。
`, buildinfo.Name, buildinfo.Version, exeName(), exeName(), exeName(), exeName(), exeName(), exeName(), exeName(), exeName(), exeName(), exeName())
}

// exeName 可执行文件名，让用法示例里显示的是客户实际改过的那个名字。
// dbStartupHint 库 / 用户不存在、口令不对时给一句能照着做的话（权限不足那条另有处理）。
// 启动时会先尝试自动建库建用户；走到这里说明它没做成（多半是进程不是 root），
// 原因在上面 [DB] 那一行。
func dbStartupHint(msg string) string {
	switch {
	case strings.Contains(msg, "SQLSTATE 28P01"):
		return "数据库口令不对：核对配置文件里 APP_DATABASE_URL 的用户名和密码，与 PostgreSQL 里建的是否一致，改完再启动。"
	case strings.Contains(msg, "SQLSTATE 3D000"),
		strings.Contains(msg, "SQLSTATE 28000") && strings.Contains(msg, "does not exist"):
		return fmt.Sprintf("数据库或数据库用户还不存在（换装 / 重装 PostgreSQL 后常见，原来的库和用户都没了），"+
			"启动时没能自动创建（原因见上面 [DB] 那一行）。用 root 执行下面这一条即可按配置文件建好库和用户，然后重新启动：\n"+
			"  %s\n"+
			"如果提示口令认证失败，在末尾加上超级用户连接串再执行一次：--dsn 'postgres://postgres:超级用户口令@127.0.0.1:5432/postgres'"+
			"（宝塔：数据库 → PgSQL 管理页里能看到口令）。也可以在面板里按配置文件的库名、用户名、密码新建数据库。", dbprep.InitDBCommand())
	}
	return ""
}

func exeName() string {
	if p, err := os.Executable(); err == nil {
		return filepath.Base(p)
	}
	return "smart"
}

func main() {
	// 子命令。无参数 = 起服务，这是绝大多数情况，也是改造前唯一的行为。
	//
	// 这些子命令原先是三个独立的二进制（migrate/seed/envcheck），随镜像
	// 一起进生产容器。装在宝塔这类面板上时"再去跑另一个可执行文件"
	// 这一步既没地方跑也没人知道跑哪个 —— 交付物应该只有一个文件。
	//
	// --version 不能改：在线更新在替换二进制之前会先跑一次新程序的
	// --version，以此确认它真的能在这台机器上执行（架构、动态库、文件完整性）。
	// 不连数据库、不占端口，所以和正在运行的实例不冲突。
	args := os.Args[1:]
	// -c/--config 指定配置文件：既能给子命令用，也能直接给服务用
	// （`smart -c /etc/smart.conf` 起服务）。等价于设 APP_CONFIG_FILE。
	if len(args) >= 2 && (args[0] == "-c" || args[0] == "--config") {
		if err := os.Setenv("APP_CONFIG_FILE", args[1]); err != nil {
			fmt.Fprintf(os.Stderr, "设置配置文件路径失败: %v\n", err)
			os.Exit(2)
		}
		args = args[2:]
	}
	if len(args) > 0 {
		os.Exit(runCommand(args[0], args[1:]))
	}

	// 创建根 context，监听 SIGINT/SIGTERM 信号
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	application, err := app.New(app.Options{
		// 单体模式迁移全量实体（含计费域），空库首次部署即可建全表
		MigrationEntities: app.FullMigrationEntities(),
	})
	if err != nil {
		// 建表权限不足是新装环境最常见的失败，而它有一条现成的修法 ——
		// 别让人对着一串 SQL 发愁，直接告诉他跑哪条命令。
		// 放在这里而不是 pkg/postgres/migrate：子命令叫什么是主程序才知道的事。
		if hint := dbStartupHint(err.Error()); hint != "" {
			hlog.Errorf("%s", hint)
		} else if strings.Contains(err.Error(), "permission denied for schema") {
			// 给能直接复制执行的整条命令（带程序所在目录）：只写「smart initdb」时，
			// 程序不在 PATH 里，客户转而照抄下面的 psql 示例，又撞上宝塔的 psql 不在 PATH 里。
			hlog.Errorf("数据库权限不足（启动时没能自动修好，原因见上面 [DB] 那一行）。用 root 执行下面这一条即可修好，然后重新启动：\n"+
				"  %s\n"+
				"如果提示口令认证失败，在末尾加上超级用户连接串再执行一次：--dsn 'postgres://postgres:超级用户口令@127.0.0.1:5432/postgres'"+
				"（宝塔：数据库 → PgSQL 管理页里能看到口令）。下面是原始错误与手工修法。", dbprep.InitDBCommand())
		}
		hlog.Fatalf("应用初始化失败: %v", err)
	}

	if err = application.Run(); err != nil {
		hlog.Fatalf("应用启动失败: %v", err)
	}

	<-ctx.Done()
	hlog.Info("收到关闭信号，正在优雅关闭...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := application.Shutdown(shutdownCtx); err != nil {
		hlog.Errorf("应用关闭失败: %v", err)
	}

	hlog.Info("服务器已优雅关闭")
}

// kvFlags 可重复的 --config k=v。
type kvFlags []string

func (k *kvFlags) String() string     { return strings.Join(*k, ",") }
func (k *kvFlags) Set(v string) error { *k = append(*k, v); return nil }
func (k kvFlags) Map() map[string]string {
	out := map[string]string{}
	for _, kv := range k {
		if i := strings.IndexByte(kv, '='); i > 0 {
			out[kv[:i]] = kv[i+1:]
		}
	}
	return out
}

// splitPositional 把不带 - 前缀的参数挑出来（flag 包遇到第一个位置参数就停止解析）。
func splitPositional(args []string) (positional, flags []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			// --config k=v 形式的值跟在后面
			if (a == "--config" || a == "-config") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		positional = append(positional, a)
	}
	return
}
