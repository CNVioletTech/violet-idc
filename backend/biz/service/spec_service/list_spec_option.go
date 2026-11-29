package spec_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListSpecOption 管理端：查询某模板下的全部规格选项
func (s *SpecService) ListSpecOption(ctx context.Context, c *app.RequestContext, req *spec.ListSpecOptionReq) (*spec.ListSpecOptionResp, int) {
	resp := &spec.ListSpecOptionResp{
		List:  []*spec.SpecOptionInfo{},
		Count: 0,
	}

	repoReq := &repo.ListSpecOptionReq{
		TemplateId: req.GetTemplateId(),
		Status:     req.Status,
	}

	result := s.specRepo.ListSpecOption(ctx, repoReq)
	if result == nil {
		return resp, code.SpecSuccess
	}

	resp.List = make([]*spec.SpecOptionInfo, 0, len(result.List))
	for i := range result.List {
		resp.List = append(resp.List, specOptionEntityToInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return resp, code.SpecSuccess
}

// specOptionEntityToInfo 将 entity.SpecOption 映射为 hertz 输出结构
func specOptionEntityToInfo(o *entity.SpecOption) *spec.SpecOptionInfo {
	if o == nil {
		return nil
	}
	return &spec.SpecOptionInfo{
		Id:          o.Id,
		TemplateId:  o.TemplateId,
		Label:       o.Label,
		Value:       o.Value,
		PriceFactor: o.PriceFactor,
		SortOrder:   int32(o.SortOrder),
		Status:      int32(o.Status),
		CreatedAt:   o.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
		UpdatedAt:   o.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
	}
}
