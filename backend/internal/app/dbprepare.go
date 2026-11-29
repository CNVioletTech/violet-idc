package app

import (
	"context"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/dbprep"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// prepareDatabase 启动时确保数据库能建表，必要时自动修。
//
// 只在**需要修**的时候才做事：绝大多数启动里 probe 一次就过了（一次
// has_schema_privilege 查询），加不了多少启动时间。
//
// 在连库之前调用（见 app.New）：库 / 用户不存在时连库本身就会失败，得先修。
//
// 修不好不在这里中止：紧接着的连库或迁移会用它自己的报错停下来，主程序再按
// 报错补一句能照着做的命令（main.go 的 dbStartupHint）。这里再 Fatal 一次只会
// 让人看到两段互相重复的错误。
func prepareDatabase(cfg *config.Config) {
	if cfg == nil || cfg.Database.URL == "" {
		return
	}
	// 配置文件路径写进提示里，好让人知道那一行该加在哪
	dbprep.SetConfigFileHint(func() string {
		if config.LoadedFile != "" {
			return config.LoadedFile
		}
		return "配置文件"
	})

	// 迁移报「没有建表权限」时给的命令里要用这台机器上真能敲出来的 psql
	// （宝塔的在 /www/server/pgsql/bin/psql，不在 PATH 里）
	migrate.SetPsqlCommand(dbprep.PsqlCommand())

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	wasReady, err := dbprep.Ensure(ctx, cfg.Database.URL, cfg.Database.SuperuserURL,
		func(format string, a ...any) { hlog.Warnf(format, a...) })
	if err != nil {
		hlog.Errorf("[DB] 数据库还不能用，且没能自动修好：%v", err)
		return
	}
	if wasReady {
		return
	}

	// 超级用户口令只为这一次准备工作而存在，用完就从配置文件里删掉 ——
	// 留在磁盘上是个长期风险，而"记得回来删"这种事没人会做。
	if cfg.Database.SuperuserURL != "" {
		if err := config.RemoveKey("APP_DATABASE_SUPERUSER_URL"); err != nil {
			hlog.Warnf("[DB] 数据库已就绪，但从配置文件删除 APP_DATABASE_SUPERUSER_URL 失败：%v"+
				" —— 请手动删掉那一行，别让超级用户口令留在磁盘上", err)
			return
		}
		if config.LoadedFile != "" {
			hlog.Warnf("[DB] 数据库已就绪；APP_DATABASE_SUPERUSER_URL 用完已从 %s 删除", config.LoadedFile)
		}
	}
}
