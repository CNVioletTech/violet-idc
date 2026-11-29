package spec_service

import (
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeleteSpecTemplate 管理端：软删除规格模板
func (s *SpecService) DeleteSpecTemplate(ctx context.Context, c *app.RequestContext, req *spec.DeleteSpecTemplateReq) (*spec.CommonResp, int) {
	resp := &spec.CommonResp{}

	if req.GetId() <= 0 {
		return resp, code.SpecTemplateInvalidInput
	}

	existing := s.specRepo.FindSpecTemplateByID(ctx, req.GetId())
	if existing == nil {
		return resp, code.SpecTemplateNotFound
	}

	if !s.specRepo.DeleteSpecTemplate(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete spec_template failed, id=%d", req.GetId())
		return resp, code.SpecTemplateDeleteFailed
	}

	return resp, code.SpecSuccess
}
