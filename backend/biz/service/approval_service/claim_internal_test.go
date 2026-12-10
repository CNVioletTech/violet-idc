package approval_service

// 复查第二轮建议修第 1 条：认领（approval_progress.executing_since）之后原逻辑 panic，认领不撤销，
// 这张单据 10 分钟内谁都审不了（审批中心和原接口都一样）；钱如果在 panic 之前已经动了，也没有审批记录。
// 认领过期的那一条见 claim_stale_internal_test.go。
//
// 用一类只在测试里注册的假单据，不碰真实业务表。单据状态看 approval_records 里有没有一条
// biz_type=<类型>-done 的标记：原逻辑「动了钱」时由测试写这条标记，之后单据就不再待审。两个版本都跑。

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
	"github.com/jackc/pgx/v5"
)

type fakeDoc struct {
	k    *Kind
	id   int64
	done string // 「钱已经动了」的标记类型
}

func newFakeDoc(t *testing.T, exec func(ctx context.Context, d *fakeDoc) *Fail) *fakeDoc {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	var one int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM approval_progress LIMIT 1`).Scan(&one); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Skipf("skip: 审批中心的表还没迁移: %v", err)
	}
	n := time.Now().UnixNano()
	d := &fakeDoc{id: n % 1e12}
	typ := fmt.Sprintf("zzclaim%d", n%1e7)
	d.done = typ + "-done"
	d.k = &Kind{Type: typ, Title: "认领测试", Capability: edition.FinanceApprovalRefund,
		ApproveAuthority: "admin:refunds::approve:post", RejectAuthority: "admin:refunds::reject:post",
		listSQL: fmt.Sprintf(`SELECT '%[1]s'::text AS biz_type, %[2]d::bigint AS biz_id, 'ZZ'::text AS biz_no, 0::bigint AS tenant_id,
			'1'::text AS amount, 0 AS raw_status,
			CASE WHEN EXISTS (SELECT 1 FROM approval_records WHERE biz_type = '%[3]s' AND biz_id = %[2]d) THEN 'approved' ELSE 'pending' END AS status,
			now() AS created_at, ''::text AS summary`, typ, d.id, d.done),
	}
	d.k.execApprove = func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail { return exec(ctx, d) }
	register(d.k)
	t.Cleanup(func() {
		delete(kinds, d.k.Type)
		bg := context.Background()
		_, _ = globals.DB.Pool.Exec(bg, `DELETE FROM approval_progress WHERE biz_type = $1`, d.k.Type)
		_, _ = globals.DB.Pool.Exec(bg, `DELETE FROM approval_records WHERE biz_type IN ($1, $2)`, d.k.Type, d.done)
	})
	return d
}

// moveMoney 原逻辑「动了钱」：单据从此不再待审。
func (d *fakeDoc) moveMoney(ctx context.Context) {
	_, _ = globals.DB.Pool.Exec(ctx, `
		INSERT INTO approval_records (biz_type, biz_id, step, total_steps, action, final, created_at)
		VALUES ($1, $2, 1, 1, 'approve', true, NOW())`, d.done, d.id)
}

func (d *fakeDoc) progressRows(t *testing.T) int {
	var n int
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM approval_progress WHERE biz_type = $1 AND biz_id = $2`, d.k.Type, d.id).Scan(&n)
	return n
}

func (d *fakeDoc) records(t *testing.T) string {
	var s string
	_ = globals.DB.Pool.QueryRow(context.Background(), `
		SELECT COALESCE(string_agg(action || ':' || source || ':' || final || ':' || admin_id, ',' ORDER BY id), '')
		  FROM approval_records WHERE biz_type = $1 AND biz_id = $2`, d.k.Type, d.id).Scan(&s)
	return s
}

func (d *fakeDoc) progress(t *testing.T) string {
	var s string
	_ = globals.DB.Pool.QueryRow(context.Background(), `
		SELECT status || ':' || (executing_since IS NOT NULL) || ':' || executing_by
		  FROM approval_progress WHERE biz_type = $1 AND biz_id = $2`, d.k.Type, d.id).Scan(&s)
	return s
}

// asSuper 一个超级管理员身份的请求上下文（不受步骤角色和权限点限制）。
func asSuper(t *testing.T, adminID int64) *app.RequestContext {
	t.Helper()
	var rid int64
	if err := globals.DB.Pool.QueryRow(context.Background(),
		`SELECT id FROM roles WHERE code = 'super_admin' AND NOT deleted ORDER BY id LIMIT 1`).Scan(&rid); err != nil {
		t.Skipf("库里没有超级管理员角色: %v", err)
	}
	c := app.NewContext(0)
	c.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: adminID, Username: "zz" + strconv.FormatInt(adminID, 10), RoleID: rid})
	return c
}

// approveCatching 审批中心通过；原逻辑 panic 时把 panic 接住返回（要验证 panic 仍然往外抛）。
func approveCatching(c *app.RequestContext, d *fakeDoc) (f *Fail, panicked any) {
	defer func() { panicked = recover() }()
	_, f = Approve(context.Background(), c, d.k.Type, d.id, ActionInput{Comment: "同意"})
	return f, nil
}

// 原逻辑在钱还没动的时候 panic：认领撤掉（第一次审批新建的进度行整行删掉），马上就能再审；panic 照样往外抛。
func TestPanicBeforeMoneyReleasesClaim(t *testing.T) {
	var boom atomic.Bool
	boom.Store(true)
	d := newFakeDoc(t, func(ctx context.Context, d *fakeDoc) *Fail {
		if boom.Load() {
			panic("原逻辑里出了个空指针")
		}
		d.moveMoney(ctx)
		return nil
	})
	if _, p := approveCatching(asSuper(t, 901), d); p == nil {
		t.Fatalf("原逻辑 panic 应照样往外抛（交给 hertz 的 recover）")
	}
	if n := d.progressRows(t); n != 0 {
		t.Fatalf("panic 在钱动之前：第一次审批新建的进度行应整行删掉，还剩 %d 行（%s）", n, d.progress(t))
	}
	if got := d.records(t); got != "" {
		t.Fatalf("钱没动不能留审批记录，得到 %q", got)
	}
	boom.Store(false)
	t0 := time.Now()
	f, p := approveCatching(asSuper(t, 902), d)
	if p != nil || f != nil {
		t.Fatalf("panic 之后马上再审应成功，得到 fail=%v panic=%v（%v 后返回）", f, p, time.Since(t0).Round(time.Millisecond))
	}
	if time.Since(t0) > 3*time.Second {
		t.Fatalf("panic 之后再审不该等认领过期，等了 %v", time.Since(t0).Round(time.Millisecond))
	}
	if got := d.records(t); got != "approve:center:true:902" {
		t.Fatalf("再审成功后应只有这一次的记录，得到 %q", got)
	}
}

// 原逻辑在钱已经动了之后 panic（比如退款已经完成、联动终止实例时出错）：补上审批记录、进度收尾，
// 不再有人能对这张单据再审一次。
func TestPanicAfterMoneyRecordsAndFinishes(t *testing.T) {
	d := newFakeDoc(t, func(ctx context.Context, d *fakeDoc) *Fail {
		d.moveMoney(ctx)
		panic("联动时出错")
	})
	if _, p := approveCatching(asSuper(t, 903), d); p == nil {
		t.Fatalf("原逻辑 panic 应照样往外抛")
	}
	if got := d.records(t); got != "approve:center:true:903" {
		t.Fatalf("钱已经动了：应补上这一次的审批记录，得到 %q", got)
	}
	if got := d.progress(t); got != "approved:false:0" {
		t.Fatalf("钱已经动了：进度应收尾为已通过、认领清掉，得到 %q", got)
	}
	t0 := time.Now()
	if f, p := approveCatching(asSuper(t, 904), d); p != nil || f == nil || f.Code != code.ApprovalNotPending {
		t.Fatalf("单据已经处理完：再审应马上回 73003，得到 fail=%v panic=%v", f, p)
	}
	if time.Since(t0) > 3*time.Second {
		t.Fatalf("不该等认领过期，等了 %v", time.Since(t0).Round(time.Millisecond))
	}
}

// 原接口（LegacyGuard 后面的原处理函数）panic：同样撤掉认领，马上能再审。
func TestLegacyGuardPanicReleasesClaim(t *testing.T) {
	d := newFakeDoc(t, func(ctx context.Context, d *fakeDoc) *Fail { return nil })
	if !moduleOn() {
		t.Skip("财务模块关着，原接口不经过审批流")
	}
	run := func(adminID int64, handler app.HandlerFunc) (panicked any) {
		defer func() { panicked = recover() }()
		c := asSuper(t, adminID)
		c.Params = param.Params{{Key: "id", Value: strconv.FormatInt(d.id, 10)}}
		c.SetHandlers(app.HandlersChain{LegacyGuard(d.k.Type, "approve"), handler})
		c.Next(context.Background())
		return nil
	}
	if p := run(905, func(ctx context.Context, c *app.RequestContext) { panic("原接口里出了个空指针") }); p == nil {
		t.Fatalf("原接口 panic 应照样往外抛")
	}
	if n := d.progressRows(t); n != 0 {
		t.Fatalf("原接口 panic、钱没动：进度行应删掉，还剩 %d 行（%s）", n, d.progress(t))
	}
	t0 := time.Now()
	p := run(906, func(ctx context.Context, c *app.RequestContext) {
		d.moveMoney(ctx)
		c.JSON(200, map[string]any{"code": code.Success, "success": true})
	})
	if p != nil {
		t.Fatalf("第二次不该 panic: %v", p)
	}
	if time.Since(t0) > 3*time.Second {
		t.Fatalf("原接口 panic 之后再审不该等认领过期，等了 %v", time.Since(t0).Round(time.Millisecond))
	}
	if got := d.records(t); got != "approve:legacy:true:906" {
		t.Fatalf("再审成功后应有原接口的这一条记录，得到 %q", got)
	}
}
