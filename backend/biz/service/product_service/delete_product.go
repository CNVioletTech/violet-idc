package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// DeleteProduct 删除商品（管理端，软删除）。有在用实例时不删，回 code.ProductInUse（规则见 DeleteProductChecked）。
// 管理端接口走 DeleteProductChecked 拿在用台数；这里保留原签名给老调用方。
func (s *ProductService) DeleteProduct(ctx context.Context, c *app.RequestContext, req *product.DeleteProductReq) (*product.CommonResp, int) {
	var resp product.CommonResp
	return &resp, s.DeleteProductChecked(ctx, req.GetId()).Code
}
