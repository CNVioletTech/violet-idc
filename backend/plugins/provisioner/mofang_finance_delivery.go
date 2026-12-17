package provisioner

// 老魔方财务（进货侧）的接入点探测，只读。
//
// 没有可用区级的位置参数：位置写在商品参数「固定配置项(JSON)」configoption 里，
// 键是上游配置项 id，没有单独的开通参数键，所以清单里没有 Placement 标记。

import (
	"context"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.EndpointProber = (*mofangFinancePlugin)(nil)

var _ plugin.ProbeLoginEachTime = (*mofangFinancePlugin)(nil)

// ProbeLogsInEachTime 老财务没有「不用登录、不带主机编号」的只读接口可探，探测只能登录一次：
// 定时探测默认不对它跑，只保留手动测试连接（复查 S2）。
func (*mofangFinancePlugin) ProbeLogsInEachTime() bool { return true }

// ProbeEndpoint 用客户账号 + API 密码登录换 JWT（POST zjmf_api_login），不吃令牌缓存。
// 平台测已保存的接入点时用的是开通链路缓存的插件实例：这里刷新的令牌就是开通用的那个，不会把它顶掉。
func (p *mofangFinancePlugin) ProbeEndpoint(ctx context.Context) error {
	c, err := p.api()
	if err != nil {
		return err
	}
	return c.Login(ctx)
}
