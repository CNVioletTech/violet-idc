package provisioner

// PVE Cloud 的交付模块能力（探测 / 镜像目录），全部只读。
// 可用区的上游位置候选走商品开通参数里标了 Placement 的字段（pvecloud.go 的清单）。

import (
	"context"

	"Printf/backend_template/pkg/plugin"
)

var (
	_ plugin.EndpointProber = (*pvecloudPlugin)(nil)
	_ plugin.ImageCatalog   = (*pvecloudPlugin)(nil)
)

// ProbeEndpoint GET /api/v1/regions 第一页（带 API Key，密钥不对回 401）。
// 走 getForOptions：上游错误只进日志，回给界面的是「哪个接口、什么状态码」。
func (p *pvecloudPlugin) ProbeEndpoint(ctx context.Context) error {
	var items []map[string]any
	return p.getForOptions(ctx, "/api/v1/regions?page=1&pageSize=1", &items)
}

// ListImages 镜像库里的系统模板（type=template），全局一份，不看位置。
func (p *pvecloudPlugin) ListImages(ctx context.Context, _ map[string]string) ([]plugin.UpstreamImage, error) {
	// 与 listImages(ctx,"template") 同一个接口，但走 getForOptions：错误不带上游响应体
	var imgs []pvImage
	if err := p.getForOptions(ctx, "/api/v1/images?page=1&pageSize=500&type=template", &imgs); err != nil {
		return nil, err
	}
	out := make([]plugin.UpstreamImage, 0, len(imgs))
	for i := range imgs {
		img := &imgs[i]
		if img.ID == "" {
			continue
		}
		name := img.Name
		if name == "" {
			name = img.ID
		}
		osType := "linux"
		if img.isWindows() {
			osType = "windows"
		}
		out = append(out, plugin.UpstreamImage{ID: img.ID, Name: name, Group: img.OSFamily, OSType: osType})
	}
	return out, nil
}
