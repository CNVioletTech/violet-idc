// 数据库就绪检查与修复（smart initdb）。
//
//	smart initdb                 检查并尽力修好（root 时用本机 postgres 超级用户）
//	smart initdb --check         只检查，不改动任何东西
//	smart initdb --dsn '…'       用指定的超级用户连接来修
//
// 正常安装用不到这条命令：**启动时会自动做同样的事**（见 internal/app 里的
// prepareDatabase）。它留给两种场合：装之前想先确认库能不能用（--check），
// 以及启动时两条特权路径都不成立、后来人工补条件之后手动补一次。
package cli

import (
	"context"
	"fmt"
	"os"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/dbprep"
)

// InitDB 检查数据库是否可用，必要时补齐，返回进程退出码。
func InitDB(checkOnly bool, superDSN string) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取配置失败: %v\n", err)
		return 1
	}
	if superDSN == "" {
		superDSN = cfg.Database.SuperuserURL
	}

	ctx := context.Background()
	if checkOnly {
		if ready, err := dbprep.Check(ctx, cfg.Database.URL); ready {
			fmt.Println("✓ 数据库已就绪：连得上，且能建表。直接启动即可。")
			return 0
		} else {
			fmt.Printf("✗ %v\n\n自动修复：去掉 --check 重跑（root）或配 APP_DATABASE_SUPERUSER_URL；\n手工修复：%s\n",
				err, dbprep.Manual(cfg.Database.URL))
			return 1
		}
	}

	wasReady, err := dbprep.Ensure(ctx, cfg.Database.URL, superDSN,
		func(format string, a ...any) { fmt.Printf(format+"\n", a...) })
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 1
	}
	if wasReady {
		fmt.Println("✓ 数据库本来就是好的，不用改。直接启动即可。")
	} else {
		fmt.Println("✓ 修复完成，现在可以启动程序了。")
	}
	return 0
}
