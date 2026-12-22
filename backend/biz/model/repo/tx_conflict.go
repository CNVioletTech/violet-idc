package repo

// 死锁 / 串行化失败的自动重试（2.6.3.1 第四轮复核 P2①）。
//
// PostgreSQL 检测到死锁（40P01）时会挑一个事务回滚，串行化失败（40001）同理；被挑中的事务什么都没做成，整个重做一遍是
// 安全的。以前续费单的 renewExtend、自动续费、付清账单后的恢复、06:00 欠费检查碰到这两种错误都直接放弃：续费单被挑中
// 回滚就成了「付了钱没续上、转人工」。现在这几处遇到就稍等一下重做，最多 TxConflictRetries 次。
//
// 根上是多行语句加锁顺序不固定（恢复、欠费检查第 1～3 步一句改好几台），已改成先按 id 排序锁住再改；重试是兜底。

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// TxConflictRetries 遇到死锁 / 串行化失败时最多重做几次。
const TxConflictRetries = 2

// IsTxConflict 是不是死锁（40P01）或串行化失败（40001）：整个事务被数据库回滚了，可以原样重做。
func IsTxConflict(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "40P01" || pgErr.Code == "40001"
}

// TxConflictBackoff 第 n 次（从 1 起）重做前稍等一下，错开刚才撞在一起的几方。ctx 结束了返回 false。
func TxConflictBackoff(ctx context.Context, n int) bool {
	d := time.Duration(n)*20*time.Millisecond + time.Duration(rand.IntN(30))*time.Millisecond
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
