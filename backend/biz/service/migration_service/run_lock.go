package migration_service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 同一来源系统同一时刻只准一个任务在写库：客户、余额、机器都按来源编号认，登记是开跑时一次读进内存的，
// 两个任务一起跑谁也看不见谁，已有客户的期初余额会各入一遍。
//
// 两道一起看：任务状态（后台任务读备份那几分钟还没开始写，也算在导入），和数据库的会话锁
// （命令行导入没有「导入中」状态；进程没了锁自动放开，不用收尾）。

const sourceLockKey = `hashtextextended('migration_run:' || $1::text, 0)`

func errSourceBusy(other int64) error {
	if other > 0 {
		return fmt.Errorf("同一来源的迁移任务 #%d 正在导入，等它结束再执行", other)
	}
	return errors.New("同一来源有别的导入或撤回正在进行（可能是命令行在跑），等它结束再执行")
}

// otherRunning 同一来源另一个正在导入的任务，没有返回 0。很久没动静的是进程中断留下的，不算在跑。
// 任务的来源可以留空、开跑后才识别出来，两边有一边还不知道就当是同一个。
func otherRunning(ctx context.Context, q rowQuerier, id int64, system string) (other int64, err error) {
	err = q.QueryRow(ctx, `SELECT COALESCE(MIN(id), 0) FROM migration_jobs
		WHERE id <> $1 AND (source_system IN ($2, '') OR $2 = '') AND status = 'running' AND updated_at > NOW() - $3::interval`, id, system, jobStaleAfter).Scan(&other)
	return other, err
}

// lockSourceInTx 试着占住这个来源到事务结束，不等待；占不到说明有导入（含命令行）或撤回正在写。
func lockSourceInTx(ctx context.Context, tx pgx.Tx, system string) (free bool, err error) {
	err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(`+sourceLockKey+`)`, system).Scan(&free)
	return free, err
}

// gateSource 后台点执行时用，和改状态同一个事务：两个任务同时点，只有一个能改成「导入中」。
func gateSource(ctx context.Context, tx pgx.Tx, id int64, system string) error {
	other, err := otherRunning(ctx, tx, id, system)
	if err != nil {
		return err
	}
	if other > 0 {
		return errSourceBusy(other)
	}
	free, err := lockSourceInTx(ctx, tx, system)
	if err != nil {
		return err
	}
	if !free {
		return errSourceBusy(0)
	}
	// 拿到锁之前可能刚有一个改完状态提交了，再看一眼
	if other, err = otherRunning(ctx, tx, id, system); err == nil && other > 0 {
		err = errSourceBusy(other)
	}
	return err
}

// claimSource 真正写库前占住这个来源，写完调 release。后台和命令行都走这里。
func claimSource(ctx context.Context, id int64, system string) (release func(), err error) {
	// 这里要一直占着一条连接，写库另外要用；池里只有一条的话会一直等下去，整站也跟着没反应
	if n := globals.DB.Pool.Config().MaxConns; n < 2 {
		return nil, fmt.Errorf("数据库最大连接数是 %d，导入至少要 2，请调大 APP_DATABASE_MAX_CONNS 再执行", n)
	}
	conn, err := globals.DB.Pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	free := false
	// 别人点执行时会占一下这把锁（见 gateSource），一瞬间就放，所以多试几次
	for i := 0; i < 10 && !free; i++ {
		if i > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+sourceLockKey+`)`, system).Scan(&free); err != nil {
			conn.Release()
			return nil, err
		}
	}
	if !free {
		conn.Release()
		return nil, errSourceBusy(0)
	}
	release = func() {
		// 会话锁要在同一个连接上放；放不掉就断开这个连接，不能带着锁还回连接池
		bg := context.WithoutCancel(ctx)
		if _, err := conn.Exec(bg, `SELECT pg_advisory_unlock(`+sourceLockKey+`)`, system); err != nil {
			hlog.CtxErrorf(ctx, "migration: 释放来源 %s 的导入锁: %v", system, err)
			_ = conn.Conn().Close(bg)
		}
		conn.Release()
	}
	other, err := otherRunning(ctx, conn, id, system)
	if err == nil && other > 0 {
		err = errSourceBusy(other)
	}
	if err != nil {
		release()
		return nil, err
	}
	return release, nil
}
