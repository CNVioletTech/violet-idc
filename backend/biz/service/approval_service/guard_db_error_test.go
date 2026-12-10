package approval_service

// 复查建议 4：原接口守卫读单据遇到数据库错误时不能放行（表还没迁移的情况除外）。

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

func runGuard(t *testing.T, bizType string) (nextCalled bool, respCode int) {
	t.Helper()
	c := app.NewContext(0)
	c.Params = append(c.Params, param.Param{Key: "id", Value: "1"})
	c.SetHandlers(app.HandlersChain{
		LegacyGuard(bizType, "approve"),
		func(ctx context.Context, c *app.RequestContext) { nextCalled = true },
	})
	c.Next(context.Background())
	var r struct {
		Code int `json:"code"`
	}
	_ = sonic.Unmarshal(c.Response.Body(), &r)
	return nextCalled, r.Code
}

func TestLegacyGuardDBErrorDoesNotPass(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	// 读单据出普通错误（这里用不存在的列造一个）：拒绝，回 73009，原接口不执行
	register(&Kind{Type: "zz_bad_column", Capability: edition.FinanceApprovalRefund,
		listSQL: `SELECT 'zz_bad_column'::text AS biz_type, r.id AS biz_id, r.refund_no::text AS biz_no, r.tenant_id,
		        r.amount::numeric::text AS amount, r.status::int AS raw_status, 'pending' AS status, r.created_at,
		        r.no_such_column::text AS summary FROM refunds r`})
	// 表还没迁移：照旧放行
	register(&Kind{Type: "zz_no_table", Capability: edition.FinanceApprovalRefund,
		listSQL: `SELECT 'zz_no_table'::text AS biz_type, x.id AS biz_id, ''::text AS biz_no, 0::bigint AS tenant_id,
		        '0' AS amount, 0 AS raw_status, 'pending' AS status, now() AS created_at, '' AS summary FROM zz_no_such_table x`})
	t.Cleanup(func() { delete(kinds, "zz_bad_column"); delete(kinds, "zz_no_table") })

	if next, rc := runGuard(t, "zz_bad_column"); next || rc != code.ApprovalSaveFailed {
		t.Fatalf("数据库错误时守卫应拒绝（73009）、不执行原接口，得到 next=%v code=%d", next, rc)
	}
	if next, _ := runGuard(t, "zz_no_table"); !next {
		t.Fatal("表还没迁移时守卫应照旧放行")
	}
}
