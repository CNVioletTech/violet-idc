package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
)

// ChannelOf 实例实际走的开通渠道：插件名和接入点（0 = 插件全局配置）。
// 解析顺序和发往上游的动作（DispatchProvisioner / SyncRemote）是同一套：主机行 → extra → 商品资源类型。
// ok=false 表示没有远端资源（手工渠道 / 没真正开通过）。给别的包按渠道分规则用（流量超额：魔方云只提醒）。
func ChannelOf(ctx context.Context, si *entity.ServiceInstance) (name string, endpointID int64, ok bool) {
	if si == nil {
		return "", 0, false
	}
	name, _, endpointID, ok = resolveProvisioner(ctx, si)
	return name, endpointID, ok
}
