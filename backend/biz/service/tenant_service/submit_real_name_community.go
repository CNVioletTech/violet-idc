package tenant_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// SubmitRealName 社区版没有实名认证（商业版见 submit_real_name.go）：接口还在（hz 生成的路由），一律回「社区版没有这个功能」。
func (s *TenantService) SubmitRealName(_ context.Context, _ *app.RequestContext, _ *tenant.SubmitRealNameReq) (*tenant.CommonResp, int) {
	return &tenant.CommonResp{}, code.EditionFeatureUnavailable
}
