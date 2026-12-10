package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminGetServiceInstance 管理端服务实例详情
func (s *ServiceInstanceService) AdminGetServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminGetServiceInstanceReq) (*service_instance.ServiceInstanceInfo, int) {
	result := s.service_instanceRepo.AdminGetServiceInstance(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found, id=%v", req.Id)
		return nil, code.ServiceInstanceNotFound
	}

	info := instanceToProto(result)
	enrichInstanceIdentities(ctx, []*service_instance.ServiceInstanceInfo{info})
	// 详情也补商品名（以前只有列表补，详情页商品名一直是空的）；商品删了照样显示原名
	enrichInstanceProducts(ctx, []*service_instance.ServiceInstanceInfo{info})
	enrichInstancePlacements(ctx, []*service_instance.ServiceInstanceInfo{info})
	enrichInstanceUpstream(ctx, []*service_instance.ServiceInstanceInfo{info})
	return info, code.Success
}
