package provisioner

// XinSSL 的接入点探测（只读）。证书商品没有「开在哪」，不实现上游位置与镜像目录。

import (
	"context"
	"net/http"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.EndpointProber = (*xinsslPlugin)(nil)

// ProbeEndpoint GET /orders 第一页（带 API Key，密钥不对回 401；只列不改）。
func (p *xinsslPlugin) ProbeEndpoint(ctx context.Context) error {
	_, err := p.call(ctx, xinsslModeFree, http.MethodGet, "/orders", nil, map[string]string{"page": "1", "page_size": "1"})
	return err
}
