package testsupport

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// oneConnWait 只有一条连接时，取连接最多等多久。正常的请求用完一条才取下一条，不会等到这么久。
const oneConnWait = 3 * time.Second

// OneConn 把测试用的连接池换成只有一条连接的，测完换回来。
//
// 用来守一条规矩：占着一条连接（开着事务、拿着会话锁、结果集没读完）的时候，不能再从同一个池里取第二条。
// 取连接没有时限，这样写的接口同时来的请求一多，就会互相等着对方手里的连接，谁也做不完。
// 池里只有一条连接时，单个请求就能看出来：取第二条必定等不到，这里报错并指出是哪一行。
func OneConn(t *testing.T) {
	t.Helper()
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("没有测试库")
	}
	tr := &acquireTracer{t: t}
	cfg := globals.DB.Pool.Config()
	cfg.MaxConns, cfg.MinConns, cfg.MinIdleConns = 1, 0, 0
	cfg.ConnConfig.Tracer = tr
	small, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("建一条连接的池: %v", err)
	}
	old := globals.DB.Pool
	globals.DB.Pool = small
	t.Cleanup(func() {
		tr.stop()
		globals.DB.Pool = old
		go small.Close() // 有连接没还回来时 Close 会一直等，不拖着测试
	})
}

// acquireTracer 给取连接加时限；等不到就让测试失败，并写出是谁在取。
type acquireTracer struct {
	mu   sync.Mutex
	t    *testing.T
	done bool
}

type acquireCancelKey struct{}

func (*acquireTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (*acquireTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (*acquireTracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	c, cancel := context.WithTimeout(ctx, oneConnWait)
	return context.WithValue(c, acquireCancelKey{}, cancel)
}

func (a *acquireTracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, d pgxpool.TraceAcquireEndData) {
	if cancel, ok := ctx.Value(acquireCancelKey{}).(context.CancelFunc); ok {
		defer cancel()
	}
	if d.Err == nil || ctx.Err() != context.DeadlineExceeded {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.done {
		a.t.Errorf("占着一条数据库连接，又去取第二条：%s", callers())
	}
}

func (a *acquireTracer) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.done = true
}

// callers 取连接的调用链，只留本仓库的代码。
func callers() string {
	pcs := make([]uintptr, 40)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	var out []string
	for {
		f, more := frames.Next()
		if strings.HasPrefix(f.Function, "Printf/backend_template/") && !strings.Contains(f.File, "/internal/testsupport/") {
			name := f.Function[strings.LastIndex(f.Function, "/")+1:]
			out = append(out, fmt.Sprintf("%s:%d", name, f.Line))
		}
		if !more {
			return strings.Join(out, " ← ")
		}
	}
}
