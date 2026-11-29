package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// validProviders 受支持的资源供应商集合。
var validProviders = map[string]struct{}{
	"":       {}, // 允许为空
	"self":   {},
	"aws":    {},
	"aliyun": {},
	"custom": {},
}

func (s *ResourceService) CreateResourceDomain(ctx context.Context, c *app.RequestContext, req *resource.CreateResourceDomainReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Name == "" || req.Code == "" {
		return resp, code.ResourceInvalidRequest
	}

	if existing := s.resourceRepo.FindResourceDomainByCode(ctx, req.Code); existing != nil {
		return resp, code.ResourceDomainCodeExists
	}

	e := &entity.ResourceDomain{
		Code: req.Code,
		Name: req.Name,
		Type: "region",
	}
	if req.ParentId != nil {
		e.ParentId = zeronull.Int8(*req.ParentId)
	}
	if req.Region != nil {
		e.Country = zeronull.Text(*req.Region)
	}
	if req.Zone != nil {
		e.City = zeronull.Text(*req.Zone)
	}
	if req.Status != nil {
		e.Status = int16(*req.Status)
	} else {
		e.Status = 1
	}
	if req.SortOrder != nil {
		e.SortOrder = int(*req.SortOrder)
	}

	ok := s.resourceRepo.CreateResourceDomain(ctx, e)
	if !ok {
		hlog.CtxErrorf(ctx, "create ResourceDomain failed, code=%s", req.Code)
		return resp, code.ResourceDomainCreateFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}

// validateProvider 校验 provider 字段是否在允许集合内（暴露给其他文件复用）。
func validateProvider(provider string) bool {
	_, ok := validProviders[provider]
	return ok
}
