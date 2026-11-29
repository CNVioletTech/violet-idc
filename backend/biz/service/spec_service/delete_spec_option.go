package spec_service

import (
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeleteSpecOption 管理端：删除单个规格选项
func (s *SpecService) DeleteSpecOption(ctx context.Context, c *app.RequestContext, req *spec.DeleteSpecOptionReq) (*spec.CommonResp, int) {
	resp := &spec.CommonResp{}

	if req.GetId() <= 0 {
		return resp, code.SpecOptionInvalidInput
	}

	existing := s.specRepo.FindSpecOptionByID(ctx, req.GetId())
	if existing == nil {
		return resp, code.SpecOptionNotFound
	}

	if !s.specRepo.DeleteSpecOption(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete spec_option failed, id=%d", req.GetId())
		return resp, code.SpecOptionDeleteFailed
	}

	return resp, code.SpecSuccess
}
