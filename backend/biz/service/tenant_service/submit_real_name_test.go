package tenant_service

// 实名提交是商业版功能（见 submit_real_name.go），测试跟着只在商业版构建里跑。

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/proto"
)

func TestTenantService_SubmitRealName(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	userID, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	ctxWithUserID(c, userID)

	s := Get()

	// 个人认证
	req := &tenant.SubmitRealNameReq{
		TenantType:   tenantTypeIndividual,
		ContactName:  "张三",
		ContactPhone: "13800000000",
	}
	_, status := s.SubmitRealName(ctx, c, req)
	if status != code.TenantRealNameSubmitted {
		t.Fatalf("SubmitRealName code = %d want %d", status, code.TenantRealNameSubmitted)
	}

	got := s.tenantRepo.FindByID(ctx, tenantID)
	if got == nil || got.RealNameStatus != realNameStatusReview {
		t.Errorf("expect status=review got=%+v", got)
	}

	// 重复提交 -> in review
	_, againCode := s.SubmitRealName(ctx, c, req)
	if againCode != code.TenantRealNameInReview {
		t.Errorf("expect TenantRealNameInReview got %d", againCode)
	}

	// 类型非法
	// 用 proto.Clone 而不是 `bad := *req`：这些 Req 结构体内嵌
	// protoimpl.MessageState（含 sync.Mutex），按值拷贝会连锁一起复制，go vet 报错。
	bad := proto.Clone(req).(*tenant.SubmitRealNameReq)
	bad.TenantType = 9
	_, badCode := s.SubmitRealName(ctx, c, bad)
	if badCode != code.TenantRealNameInvalidType {
		t.Errorf("expect TenantRealNameInvalidType got %d", badCode)
	}

	// 企业缺字段
	ent := &tenant.SubmitRealNameReq{
		TenantType:   tenantTypeEnterprise,
		ContactName:  "李四",
		ContactPhone: "13800000001",
	}
	_, entCode := s.SubmitRealName(ctx, c, ent)
	if entCode != code.TenantRealNameEnterpriseRequired {
		t.Errorf("expect TenantRealNameEnterpriseRequired got %d", entCode)
	}

	// 缺失身份
	c2 := app.NewContext(1)
	_, miss := s.SubmitRealName(ctx, c2, req)
	if miss != code.TenantUserIdentityMissing {
		t.Errorf("expect TenantUserIdentityMissing got %d", miss)
	}
}
