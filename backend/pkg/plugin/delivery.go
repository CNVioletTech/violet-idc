package plugin

import (
	"context"
	"errors"
)

// 交付模块（接入点 / 可用区 / 镜像）用到的可选能力。
//
// 都是 provisioner 插件的**可选**接口：没实现的插件在接入点页上显示「不支持探测」、
// 镜像不能按接入点导入，开通链路完全不受影响。只允许做**只读**调用——不得在上游创建、
// 修改、删除任何资源。登录换令牌（POST login）不算写操作，可以用。
//
// 可用区「上游位置」的候选不需要单独的接口：商品开通参数里标了 Placement=zone 的字段
// 就是位置键（见 ConfigField.Placement），候选项走插件已有的 OptionSource.Options(键, 已选的上级)。

// ErrProbeUnsupported 插件没实现 EndpointProber 时由平台返回（插件自己不用返回它）。
var ErrProbeUnsupported = errors.New("该类型的接入点不支持探测")

// EndpointProber 接入点探测：用这份接入点配置对上游做一次最轻的只读调用，
// 证明「地址能通、凭据有效」。返回 nil 即通讯正常。
//
// 实现要点：
//   - 只读：GET 版本号 / 区域列表第一页 / 登录换令牌这一类；
//   - 错误信息不要带上游响应体原文（可能有账号、内部栈），说清「哪个接口、什么状态码」；
//   - 超时由平台通过 ctx 控制，插件不用自己再套。
type EndpointProber interface {
	ProbeEndpoint(ctx context.Context) error
}

// ProbeLoginEachTime 是 EndpointProber 的可选补充：这个插件的探测每次都得重新登录上游
// （上游没有「不用登录、不带编号」的只读接口可探）。返回 true 时，定时探测默认不对它的接入点跑，
// 只保留管理员手动测试连接——免得每隔几分钟登录一次上游（上游可能有登录频率限制、登录提醒或风控）。
// 平台的系统配置 delivery.endpoint_probe_login=1 可以让定时探测也对它跑。
//
// 能复用登录态的插件不要实现它：平台测已保存的接入点时用的是开通链路缓存的那个插件实例（带着令牌），
// 探测走现有会话即可，不会每次新登录。
type ProbeLoginEachTime interface {
	ProbeLogsInEachTime() bool
}

// UpstreamImage 上游的一个镜像 / 系统模板。
type UpstreamImage struct {
	ID     string `json:"id"`              // 上游镜像 ID（开通时传给上游的 os / template）
	Name   string `json:"name"`            // 上游显示名
	Group  string `json:"group,omitempty"` // 上游分组（魔方云的系统分组），没有留空
	OSType string `json:"os_type"`         // windows / linux；插件判断不了留空，由平台按名称猜
}

// ImageCatalog 上游镜像目录：列出这个接入点上能用来开通的镜像。
//
// loc 是绑定了该接入点的可用区记下的上游位置（插件参数键 → 值，如 {"region":"1","node":"10"}），
// 需要位置才能列镜像的插件（魔方云按节点）从这里取；镜像是全局的插件（PVE）忽略它。
// 平台会对每个绑定的位置各调一次，再按镜像 ID 去重。
type ImageCatalog interface {
	ListImages(ctx context.Context, loc map[string]string) ([]UpstreamImage, error)
}
