package app

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// checkSchemaAtStartup 启动时对着迁移清单查表（主人 12-14 定 Q72），缺表就在日志里醒目地说「请先运行 smart migrate」。
// 只提醒不拦：查询失败、缺表都不影响启动。后台首页的提示见 biz/handler/setup（deploy_issues 里的 db_missing_tables）。
func checkSchemaAtStartup(db *postgres.Postgres, entities []migrate.Entity) {
	if db == nil || db.Pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	missing, err := globals.CheckSchema(ctx, db.Pool, entities)
	if err != nil {
		hlog.Warnf("[DB] 启动查表没查成（不影响启动）: %v", err)
		return
	}
	logMissingTables(missing)
}

// logMissingTables 缺表时打一段醒目的提示（Error 级别：日志级别调成 warn / error 的站也看得到）。
func logMissingTables(missing []string) {
	if len(missing) == 0 {
		return
	}
	const bar = "[DB] ================================================================"
	hlog.Errorf("%s", bar)
	hlog.Errorf("[DB] 请先运行 smart migrate！%s", globals.SchemaHint(missing))
	hlog.Errorf("[DB] 怎么办：%s", globals.SchemaFix)
	hlog.Errorf("[DB] （只提醒，不拦启动；后台首页也会显示这条提示，建完表后自动消失）")
	hlog.Errorf("%s", bar)
}
