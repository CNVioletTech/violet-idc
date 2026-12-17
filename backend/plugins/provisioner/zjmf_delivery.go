package provisioner

// 魔方业务系统 V10（进货侧）的接入点探测，只读。
//
// 没有可用区级的位置参数：V10 的区域（data_center_id）、线路（line_id）写在商品参数
// 「固定配置项(JSON)」里，不是单独的开通参数键，这一步不加参数（只加标记，不改参数），
// 所以清单里没有 Placement 标记。镜像是上游商品的配置项（image_id），也不做镜像目录。

import (
	"context"
	"fmt"
	"net/http"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.EndpointProber = (*zjmfPlugin)(nil)

// ProbeEndpoint 用现有会话读一次主机列表第一页（GET console/v1/host，只读）：能读到就是地址通、凭据对。
// 没有令牌或令牌过期时 Call 才登录，上游回 401 时重新登录一次再读——不再每次探测都强制登录
// （平台测已保存的接入点时用的是开通链路缓存的插件实例，令牌和开通共用，见复查 S2）。
func (p *zjmfPlugin) ProbeEndpoint(ctx context.Context) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	r, err := c.Call(ctx, http.MethodGet, "console/v1/host", map[string]any{"page": 1, "limit": 1})
	if err != nil {
		return err
	}
	if !r.OK() {
		return fmt.Errorf("zjmf console/v1/host: 上游返回 %d", r.Status)
	}
	return nil
}
