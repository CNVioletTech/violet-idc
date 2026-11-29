package updater

import "fmt"

// errBlocked 版本跨度过大时的说明。
// 要把"为什么不让升"说清楚，否则管理员只会反复点升级按钮。
func errBlocked(cur, min string) error {
	return fmt.Errorf("当前版本 %s 过低，需先升级到 %s 或更高版本"+
		"（中间版本可能包含必须依次执行的数据迁移）", cur, min)
}
