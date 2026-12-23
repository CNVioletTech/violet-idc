package provisioner

// 上游购物车的锁。
//
// 魔方业务系统（v10）和老魔方财务的购物车都是一个客户账号一份，本站在上游就是一个客户账号；开通是
// 「清空购物车 → 加购 → 结算」三个请求，两单交错就会把配置串掉，或者多买一台没人认领。
// 所以同一个「上游地址 + 账号」从清空到结算返回一次只能有一单（同一账号配成两个接入点也算同一个）。
//
// 先在进程内排队，排到了再去拿数据库锁（防别的副本）：等的人不占数据库连接，开卖时才不会把连接池占满。
// 等太久就返回 plugin.ErrUpstreamBusy，由执行器放回队列。

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// cartWaitMax 排队最多等多久（测试会调短）。锁里三个请求，单个请求最长 60 秒。
	cartWaitMax = 2 * time.Minute
	// cartDBRetry 数据库锁被别的副本占着时，隔多久再试一次；两次之间不占连接。
	cartDBRetry = time.Second
	// cartDBTimeout 拿连接、加锁、解锁各自的上限。
	cartDBTimeout = 5 * time.Second
)

// cartSlots 进程内的队：上游账号 → 容量为 1 的通道，放得进去就是排到了。
var cartSlots sync.Map

// cartLockKey 「上游地址 + 账号」归一：不分 http / https、大小写、结尾的斜杠、默认端口。
func cartLockKey(baseURL, account string) string {
	addr := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if u, err := url.Parse(addr); err == nil && u.Host != "" {
		host := u.Host
		if p := u.Port(); p == "80" || p == "443" {
			host = strings.TrimSuffix(host, ":"+p)
		}
		addr = host + strings.TrimRight(u.Path, "/")
	}
	return addr + "|" + strings.ToLower(strings.TrimSpace(account))
}

// lockUpstreamCart 独占这个上游账号的购物车。返回的 unlock 可以重复调用。
func lockUpstreamCart(ctx context.Context, baseURL, account string) (unlock func(), err error) {
	key := cartLockKey(baseURL, account)
	q := plugin.UpstreamQueueFrom(ctx)
	wait := cartWaitMax
	if q.MaxWait > 0 {
		wait = q.MaxWait
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	waited := false
	noteWait := func() {
		if !waited && q.OnWait != nil {
			q.OnWait()
		}
		waited = true
	}

	v, _ := cartSlots.LoadOrStore(key, make(chan struct{}, 1))
	slot := v.(chan struct{})
	select {
	case slot <- struct{}{}:
	default:
		noteWait()
		select {
		case slot <- struct{}{}:
		case <-wctx.Done():
			return nil, plugin.ErrUpstreamBusy
		}
	}
	releaseDB, err := lockCartDB(wctx, key, noteWait)
	if err != nil {
		<-slot
		return nil, err
	}
	var once sync.Once
	unlock = func() {
		once.Do(func() {
			releaseDB()
			<-slot
		})
	}
	if waited && q.OnReady != nil && !q.OnReady() {
		unlock()
		return nil, plugin.ErrUpstreamBusy
	}
	return unlock, nil
}

// lockCartDB 拿数据库咨询锁；被别的副本占着就隔一会儿再试，到点返回 ErrUpstreamBusy。
// 没有数据库（单测、命令行工具）时只靠进程内的队。
func lockCartDB(ctx context.Context, key string, noteWait func()) (func(), error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return func() {}, nil
	}
	for {
		conn, locked, err := tryCartDB(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("%w（拿不到数据库锁：%v）", plugin.ErrUpstreamBusy, err)
		}
		if locked {
			return func() { unlockCartDB(ctx, conn, key) }, nil
		}
		noteWait()
		select {
		case <-time.After(cartDBRetry):
		case <-ctx.Done():
			return nil, plugin.ErrUpstreamBusy
		}
	}
}

const cartLockIDSQL = `hashtextextended('upstream_cart:' || $1::text, 0)`

func tryCartDB(ctx context.Context, key string) (*pgxpool.Conn, bool, error) {
	c, cancel := context.WithTimeout(ctx, cartDBTimeout)
	defer cancel()
	conn, err := globals.DB.Pool.Acquire(c)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err := conn.QueryRow(c, `SELECT pg_try_advisory_lock(`+cartLockIDSQL+`)`, key).Scan(&ok); err != nil {
		dropCartConn(conn) // 锁可能已经加上了，只是结果没读回来：断开会话，锁跟着放掉
		return nil, false, err
	}
	if !ok {
		conn.Release()
		return nil, false, nil
	}
	return conn, true, nil
}

// unlockCartDB 解锁并还连接；解不开就断开会话，不能带着锁还回连接池。
func unlockCartDB(ctx context.Context, conn *pgxpool.Conn, key string) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), cartDBTimeout)
	defer cancel()
	if _, err := conn.Exec(c, `SELECT pg_advisory_unlock(`+cartLockIDSQL+`)`, key); err != nil {
		hlog.CtxWarnf(ctx, "上游购物车解锁失败，断开这条数据库连接: %v", err)
		dropCartConn(conn)
		return
	}
	conn.Release()
}

func dropCartConn(conn *pgxpool.Conn) {
	c, cancel := context.WithTimeout(context.Background(), cartDBTimeout)
	defer cancel()
	_ = conn.Conn().Close(c)
	conn.Release()
}
