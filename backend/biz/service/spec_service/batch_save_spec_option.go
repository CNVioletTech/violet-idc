package spec_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// BatchSaveSpecOption 管理端：用入参 options 替换某模板下的全部规格选项（事务内 DELETE + INSERT）。
// 状态带了就按带的存（0、2 都是停用），没带的沿用这一项原来的状态，新加的默认启用。
// 原来有选项、这次交空的，要带 confirm_empty 才清空（见 utils.BlockReplaceToEmpty）。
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
			Status:     repo.SpecOptionStatusKeep,
		}
		if in.Id != nil {
			opt.Id = *in.Id
		}
		if in.Status != nil {
			opt.Status = int16(*in.Status)
			if opt.Status < 0 {
				return resp, code.SpecOptionInvalidInput
			}
		}
		if in.PriceFactor != nil && *in.PriceFactor != "" {
			opt.PriceFactor = *in.PriceFactor
		} else {
			opt.PriceFactor = "1"
		}
		entities = append(entities, opt)
	}

	// 库里原来有、这次交上来是空的：没带确认标记就拦下（页面没取到数据时交上来的就是空列表）
	if len(entities) == 0 {
		var existing int64
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM spec_options WHERE template_id = $1`, req.GetTemplateId()).Scan(&existing); err != nil {
			hlog.CtxErrorf(ctx, "count spec_options failed, template_id=%d: %v", req.GetTemplateId(), err)
			return resp, code.SpecOptionBatchSaveFailed
		}
		if utils.BlockReplaceToEmpty(ctx, c, 0, existing, "选项") {
			return resp, code.ReplaceToEmptyNeedsConfirm
		}
	}

	if !s.specRepo.BatchSaveSpecOption(ctx, req.GetTemplateId(), entities) {
		hlog.CtxErrorf(ctx, "batch save spec_options failed, template_id=%d", req.GetTemplateId())
		return resp, code.SpecOptionBatchSaveFailed
	}

	return resp, code.SpecSuccess
}
