package provisioner

// 通用上游（另一套 smart 的开放供货 API）的接入点探测，只读。
//
// 开在哪由上游商品决定（upstream_product_id），没有可用区级的位置参数；镜像也挂在上游商品上，
// 这一步不做镜像目录。

import (
	"context"
	"net/http"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.EndpointProber = (*upstreamPlugin)(nil)

// ProbeEndpoint GET /products 第一页（HMAC 签名，密钥不对上游回 401）。
func (p *upstreamPlugin) ProbeEndpoint(ctx context.Context) error {
	_, err := p.call(ctx, http.MethodGet, "/products?page=1&limit=1", nil)
	return err
}
