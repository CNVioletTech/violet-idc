package service_instance_service

// 变配时线路的检查（第三步一期），规则与实现在 route_policy.ChangeGate（升级试算也用它）：
//   - 线路关了「升级」：客户的升级下单拦下（降级不拦）；
//   - 已归线路的实例，变配请求里不能改由线路决定的规格（魔方 V10 的 line_id、data_center_id）；
//   - 没归线路的老实例改这些规格 = 换到另一条线路，按新购口径判定目标线路，不过就拒。

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"

	"google.golang.org/protobuf/types/known/structpb"
)

// routeChangeGate 变配前的线路检查。upgrade=true 时另查「升级」开关。
func routeChangeGate(ctx context.Context, existing *entity.ServiceInstance, specs *structpb.Struct, upgrade bool) int {
	in := route_policy.ChangeInput{InstanceID: existing.Id, ProductID: existing.ProductId, TenantID: existing.TenantId,
		Current: anyToMap(existing.Specs), Upgrade: upgrade}
	if specs != nil {
		in.Want = specs.AsMap()
	}
	if f := route_policy.ChangeGate(ctx, in); f != nil {
		if f.Detail != "" {
			errdetail.Set(ctx, f.Detail)
		}
		return f.Code
	}
	return code.Success
}
