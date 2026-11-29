package spec_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// CreateSpecTemplate 管理端：为商品创建一个规格模板
func (s *SpecService) CreateSpecTemplate(ctx context.Context, c *app.RequestContext, req *spec.CreateSpecTemplateReq) (*spec.CommonResp, int) {
	resp := &spec.CommonResp{}

	if req.GetProductId() <= 0 || req.GetName() == "" || req.GetCode() == "" || req.GetInputType() == "" {
		return resp, code.SpecTemplateInvalidInput
	}

	tpl := &entity.SpecTemplate{
		ProductId: req.GetProductId(),
		Name:      req.GetName(),
		Code:      req.GetCode(),
		InputType: req.GetInputType(),
		Required:  req.GetRequired() == 1,
		SortOrder: int(req.GetSortOrder()),
		Status:    int16(req.GetStatus()),
	}
	if tpl.Status == 0 {
		tpl.Status = 1
	}
	if req.Unit != nil {
		tpl.Unit = zeronull.Text(*req.Unit)
	}
	if req.DefaultValue != nil {
		tpl.DefaultValue = zeronull.Text(*req.DefaultValue)
	}
	if req.MinValue != nil && *req.MinValue != "" {
		tpl.MinValue = req.MinValue
	}
	if req.MaxValue != nil && *req.MaxValue != "" {
		tpl.MaxValue = req.MaxValue
	}
	if req.Step != nil && *req.Step != "" {
		tpl.Step = req.Step
	}

	if !s.specRepo.CreateSpecTemplate(ctx, tpl) {
		hlog.CtxErrorf(ctx, "create spec_template failed product_id=%d code=%s", tpl.ProductId, tpl.Code)
		return resp, code.SpecTemplateCreateFailed
	}
	// 向导要拿新模板 id 去批量保存选项；不带 id 的话档位一个都存不上
	utils.SetCreatedID(c, tpl.Id)

	return resp, code.SpecSuccess
}
