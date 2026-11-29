package spec_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"
	"fmt"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListSpecTemplate 管理端：查询某商品下的规格模板列表
func (s *SpecService) ListSpecTemplate(ctx context.Context, c *app.RequestContext, req *spec.ListSpecTemplateReq) (*spec.ListSpecTemplateResp, int) {
	resp := &spec.ListSpecTemplateResp{
		List:  []*spec.SpecTemplateInfo{},
		Count: 0,
	}

	repoReq := &repo.ListSpecTemplateReq{
		ProductId: req.GetProductId(),
		Status:    req.Status,
	}

	result := s.specRepo.ListSpecTemplate(ctx, repoReq)
	if result == nil {
		return resp, code.SpecSuccess
	}

	// 下拉型的取值在选项里：列表一并带出（含停用的），后台「取值范围」列直接显示，
	// 不用逐行点「选项」才看得到（迁移过来的商品被当成「数值没导进来」）
	ids := make([]int64, 0, len(result.List))
	for i := range result.List {
		ids = append(ids, result.List[i].Id)
	}
	optsByTpl := s.specRepo.ListSpecOptionsByTemplates(ctx, ids)
	resp.List = make([]*spec.SpecTemplateInfo, 0, len(result.List))
	for i := range result.List {
		info := specTemplateEntityToInfo(&result.List[i])
		for j := range optsByTpl[result.List[i].Id] {
			info.Options = append(info.Options, specOptionEntityToInfo(&optsByTpl[result.List[i].Id][j]))
		}
		resp.List = append(resp.List, info)
	}
	resp.Count = result.Count
	return resp, code.SpecSuccess
}

// specTemplateEntityToInfo 将 entity.SpecTemplate 映射为 hertz 输出结构
func specTemplateEntityToInfo(t *entity.SpecTemplate) *spec.SpecTemplateInfo {
	if t == nil {
		return nil
	}
	required := int32(0)
	if t.Required {
		required = 1
	}
	return &spec.SpecTemplateInfo{
		When:         specWhen(t.DependsOn),
		Id:           t.Id,
		ProductId:    t.ProductId,
		Name:         t.Name,
		Code:         t.Code,
		InputType:    t.InputType,
		Unit:         string(t.Unit),
		Required:     required,
		DefaultValue: string(t.DefaultValue),
		SortOrder:    int32(t.SortOrder),
		Status:       int32(t.Status),
		MinValue:     derefStr(t.MinValue),
		MaxValue:     derefStr(t.MaxValue),
		Step:         derefStr(t.Step),
		CreatedAt:    t.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
		UpdatedAt:    t.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
	}
}

// derefStr 解引用可空字符串列，NULL 返回空串
func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// specWhen 把 spec_templates.depends_on 转成接口里的 when（{规格code: 值}），
// 与用户端商品详情（product_service.specWhen）同一形状，后台规格页据此显示「显示条件」。
func specWhen(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		out[k] = fmt.Sprint(val)
	}
	return out
}
