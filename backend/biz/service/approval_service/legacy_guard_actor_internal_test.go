package approval_service

// 安全检查「顺带提示」第一条：原接口守卫（LegacyGuard）取不到操作人时放行，原接口照样执行。
// 现在取不到操作人就拒绝（73004），原接口不执行。假单据的夹具在 claim_internal_test.go。两个版本都跑。

import (
	"context"
	"strconv"
	"testing"

	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

func TestLegacyGuardRejectsWithoutActor(t *testing.T) {
	d := newFakeDoc(t, func(ctx context.Context, d *fakeDoc) *Fail { return nil })
	if !moduleOn() {
		t.Skip("财务模块关着，原接口不经过审批流")
	}
	ran := false
	c := app.NewContext(0) // 没有管理员身份
	c.Params = param.Params{{Key: "id", Value: strconv.FormatInt(d.id, 10)}}
	c.SetHandlers(app.HandlersChain{LegacyGuard(d.k.Type, "approve"), func(ctx context.Context, c *app.RequestContext) {
		ran = true
		d.moveMoney(ctx)
	}})
	c.Next(context.Background())
	if ran {
		t.Fatalf("取不到操作人时原接口不能执行")
	}
	var r struct {
		Code int `json:"code"`
	}
	_ = sonic.Unmarshal(c.Response.Body(), &r)
	if r.Code != code.ApprovalRoleDenied {
		t.Fatalf("取不到操作人应回 %d，得到 %d（%s）", code.ApprovalRoleDenied, r.Code, c.Response.Body())
	}
	if got := d.records(t); got != "" {
		t.Fatalf("不能留审批记录，得到 %q", got)
	}
}
