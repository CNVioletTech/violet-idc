package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"Printf/backend_template/internal/bootstrap"
	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

// firstRun 空系统首次启动时把自己装完：超管角色 + 超管账号，
// 并把「怎么进后台」这件事写在两个人一定看得到的地方（启动日志 + 一个文件）。
//
// 为什么放进启动流程，而不是继续让人跑一条 seed 命令：
// 装在宝塔这类面板上时，客户手里只有一个「启动」按钮和一个日志窗口，
// 没有地方执行 `docker exec … seed --minimal --i-know`，
// 而后台入口码此前只能进数据库 `SELECT value FROM config WHERE key='admin.entry_code'`
// 才拿得到 —— 这两步是客户反馈「部署太繁琐」时点名的两处。
//
// 判据是**管理员表为空**，不是某个标记文件：标记文件会随目录被误删，
// 而"一个管理员都没有"本身就等价于"这套系统还没人能登录"。
// 库里已经有管理员时，这里一个字都不写。
func firstRun(ctx context.Context, db *pgxpool.Pool, cfg *config.Config, entryCode string) {
	if db == nil {
		return
	}
	exists, err := bootstrap.AdminExists(ctx, db)
	if err != nil {
		hlog.Errorf("[INIT] 检查管理员账号失败，跳过首次初始化: %v", err)
		return
	}
	if exists {
		// 不能静默跳过：客户拿旧库换个目录重新建项目时，看到的就是
		// "日志里没有账号密码"，然后以为初始化坏了。说清楚为什么没建、密码去哪找。
		hlog.Infof("[INIT] 数据库里已有管理员账号，跳过首次初始化（账号密码是首次安装时打印的，"+
			"也在当时目录的 install-info.txt 里）。找不回来了就在服务器上执行：%s admin reset-password", exeName())
		return
	}

	hlog.Infof("[INIT] 空系统首次启动，正在初始化超管账号与权限…")
	res, err := bootstrap.EnsureMinimal(ctx, db)
	if err != nil {
		// 不 Fatal：服务本身是好的，管理员可以事后跑 `smart seed` 补。
		// 起不来的话客户连日志里这句提示都看不到。
		hlog.Errorf("[INIT] 初始化失败: %v —— 请在服务器上执行 `%s seed --i-know` 补建超管账号",
			err, exeName())
		return
	}
	if err := res.MarkMustChangePassword(ctx, db); err != nil {
		hlog.Warnf("[INIT] 打「必须改密码」标记失败（不影响使用）: %v", err)
	}

	lines := []string{
		"====================================================",
		"  初始化完成。以下信息只显示这一次，请立即保存。",
		"",
		"  管理员账号: " + bootstrap.AdminUsername,
		"  管理员密码: " + res.Password,
		"  后台入口码: " + entryCode,
		"  后台地址:   https://<你的域名>/console/e/" + entryCode,
		"  用户端:     https://<你的域名>/console/",
		"",
		"  不带入口码的 /console/e/* 一律 404，扫描器看不到后台。",
		"  首次登录后请立刻修改密码 —— 上面这段密码在日志里是明文。",
		"====================================================",
	}
	for _, l := range lines {
		hlog.Warn(l)
	}
	writeInstallInfo(cfg, lines)
}

// writeInstallInfo 把首次初始化的信息落到数据目录下的 install-info.txt（0600）。
//
// 日志会滚动，面板的日志窗口也可能只留最后几百行；客户第二天回来找密码时
// 那几行常常已经不在了。落一个文件是兜底 —— 权限 0600，且文件里写明
// 改完密码就该删掉它。
func writeInstallInfo(cfg *config.Config, lines []string) {
	if cfg == nil || cfg.DataDir == "" {
		return
	}
	path := filepath.Join(cfg.DataDir, "install-info.txt")
	body := fmt.Sprintf("%s\n\n%s\n\n%s\n",
		"紫薇 IDC 业务管理系统首次初始化 "+time.Now().Format("2006-01-02 15:04:05"),
		strings.Join(lines, "\n"),
		"改完密码后请删除本文件。")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		hlog.Warnf("[INIT] 写 %s 失败（不影响使用）: %v", path, err)
		return
	}
	hlog.Warnf("[INIT] 以上信息同时写入 %s（权限 0600，改完密码请删除）", path)
}

// exeName 可执行文件名，让提示里显示客户实际在用的那个名字。
func exeName() string {
	if p, err := os.Executable(); err == nil {
		return "./" + filepath.Base(p)
	}
	return "./smart"
}
