package spec_service

import (
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// UpdateSpecTemplate 管理端：更新规格模板（仅覆盖请求中提供的字段）
func (s *SpecService) UpdateSpecTemplate(ctx context.Context, c *app.RequestContext, req *spec.UpdateSpecTemplateReq) (*spec.CommonResp, int) {
	resp := &spec.CommonResp{}

	if req.GetId() <= 0 {
		return resp, code.SpecTemplateInvalidInput
	}

	existing := s.specRepo.FindSpecTemplateByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "spec_template not found, id=%d", req.GetId())
		return resp, code.SpecTemplateNotFound
	}

	// 仅按字段是否提供来更新，避免清空未传字段
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Code != nil {
		existing.Code = *req.Code
	}
	if req.InputType != nil {
		existing.InputType = *req.InputType
	}
	if req.Unit != nil {
		existing.Unit = zeronull.Text(*req.Unit)
	}
	if req.Required != nil {
		existing.Required = *req.Required == 1
	}
	if req.DefaultValue != nil {
		existing.DefaultValue = zeronull.Text(*req.DefaultValue)
	}
	if req.SortOrder != nil {
		existing.SortOrder = int(*req.SortOrder)
	}
	if req.Status != nil {
		existing.Status = int16(*req.Status)
	}
	if req.MinValue != nil {
		existing.MinValue = req.MinValue
	}
	if req.MaxValue != nil {
		existing.MaxValue = req.MaxValue
	}
	if req.Step != nil {
		existing.Step = req.Step
	}

	if !s.specRepo.UpdateSpecTemplate(ctx, existing) {
		hlog.CtxErrorf(ctx, "update spec_template failed, id=%d", existing.Id)
		return resp, code.SpecTemplateUpdateFailed
	}

	return resp, code.SpecSuccess
}
