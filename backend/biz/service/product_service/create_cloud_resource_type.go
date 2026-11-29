package product_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// CreateCloudResourceType 创建云资源类型（管理端）
func (s *ProductService) CreateCloudResourceType(ctx context.Context, c *app.RequestContext, req *product.CreateCloudResourceTypeReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	// 编码：留空则自动生成；否则校验唯一
	codeVal := req.GetCode()
	if codeVal == "" {
		codeVal = genCode("rt")
	} else if exists := s.productRepo.GetCloudResourceTypeByCode(ctx, codeVal); exists != nil {
		return &resp, code.CloudResourceTypeAlreadyExists
	}

	status := int16(1)
	if req.Status != nil && *req.Status > 0 {
		status = int16(*req.Status)
	}

	provisioner := req.GetProvisionerType()
	if provisioner == "" {
		provisioner = "manual" // 默认状态流转
	}
	ent := &entity.CloudResourceType{
		Name:            req.GetName(),
		Code:            codeVal,
		Description:     zeronull.Text(req.GetDescription()),
		Icon:            zeronull.Text(req.GetIcon()),
		ProvisionerType: provisioner,
		SortOrder:       int(req.GetSortOrder()),
		Status:          status,
	}

	if !s.productRepo.CreateCloudResourceType(ctx, ent) {
		hlog.CtxErrorf(ctx, "create CloudResourceType failed, code=%v", req.GetCode())
		return &resp, code.CloudResourceTypeCreateFailed
	}
	utils.SetCreatedID(c, ent.Id)

	return &resp, code.ProductSuccess
}
