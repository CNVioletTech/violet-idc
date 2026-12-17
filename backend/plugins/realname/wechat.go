package realname

import (
	"context"

	"Printf/backend_template/pkg/plugin"
)

// wechatPlugin 微信实名认证——**只留接口位，故意不实现、也不注册**。
//
// 为什么不做（2026-07 调研结论，见 docs/product-decisions.md 第 2 条）：
//
//   - 微信侧能做实名核验的产品只有两条路：
//     1) 微信城市服务「实名信息校验」——只对小程序开放，用户须在小程序内授权；
//     2) 微信支付「实名验证」/ 人脸核身——同样要求小程序载体，且人脸核身
//     还需要额外的类目审批 + 行业资质。
//   - 两条路都以「有小程序」为前提。本平台当前只有 Vue3 网页控制台，没有小程序，
//     用户无处授权，接了也跑不通。
//
// 所以这里保留一个编译期可校验的骨架：类型已经满足 plugin.RealNamePlugin，
// 以后真有了小程序，把三个方法填上、加一行 init() 注册即可，
// 上层 service / 管理端 / 前端一行都不用改。
//
// 注意：**没有 init() 注册**是有意的。注册进去它就会出现在后台插件列表里，
// 运营点了「启用」之后所有实名请求都会撞 ErrRealNameNotImplemented——
// 与其给一个能开但必坏的开关，不如让它压根不出现。
type wechatPlugin struct{}

func (wechatPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "wechat_realname",
		Type:        plugin.TypeRealName,
		Title:       "微信实名认证",
		Version:     "0.0.0",
		Description: "占位，未实现：微信实名核验要求小程序载体，当前平台无小程序",
	}
}

func (wechatPlugin) Initialize(context.Context, plugin.RealNameInitRequest) (*plugin.RealNameInitResult, error) {
	return nil, plugin.ErrRealNameNotImplemented
}

func (wechatPlugin) CertifyURL(context.Context, string) (string, error) {
	return "", plugin.ErrRealNameNotImplemented
}

func (wechatPlugin) Query(context.Context, string) (*plugin.RealNameQueryResult, error) {
	return nil, plugin.ErrRealNameNotImplemented
}

// 编译期保证骨架与接口一致：接口以后改了签名，这里会先报错。
var _ plugin.RealNamePlugin = wechatPlugin{}
