package spec_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BatchSaveSpecOption 管理端：用入参 options 替换某模板下的全部规格选项（事务内 DELETE + INSERT）
func (s *SpecService) BatchSaveSpecOption(ctx context.Context, c *app.RequestContext, req *spec.BatchSaveSpecOptionReq) (*spec.CommonResp, int) {
	resp := &spec.CommonResp{}

	if req.GetTemplateId() <= 0 {
		return resp, code.SpecOptionInvalidInput
	}

	// 模板必须存在
	if s.specRepo.FindSpecTemplateByID(ctx, req.GetTemplateId()) == nil {
		return resp, code.SpecTemplateNotFound
	}

	// 转换 hertz 入参 -> entity
	entities := make([]*entity.SpecOption, 0, len(req.GetOptions()))
	for _, in := range req.GetOptions() {
		if in == nil {
			continue
		}
		if in.GetLabel() == "" || in.GetValue() == "" {
			return resp, code.SpecOptionInvalidInput
		}
		opt := &entity.SpecOption{
			TemplateId: req.GetTemplateId(),
			Label:      in.GetLabel(),
			Value:      in.GetValue(),
			SortOrder:  int(in.GetSortOrder()),
			Status:     int16(in.GetStatus()),
		}
		if in.PriceFactor != nil && *in.PriceFactor != "" {
			opt.PriceFactor = *in.PriceFactor
		} else {
			opt.PriceFactor = "1"
		}
		if opt.Status == 0 {
			opt.Status = 1
		}
		entities = append(entities, opt)
	}

	if !s.specRepo.BatchSaveSpecOption(ctx, req.GetTemplateId(), entities) {
		hlog.CtxErrorf(ctx, "batch save spec_options failed, template_id=%d", req.GetTemplateId())
		return resp, code.SpecOptionBatchSaveFailed
	}

	return resp, code.SpecSuccess
}
