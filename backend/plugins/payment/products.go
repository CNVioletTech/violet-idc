package payment

import (
	"fmt"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

// productDef 渠道下的一种支付产品（需求表 #4）。
//
// 后台插件配置里每种产品一个开关（「已签约：xxx」），站长签了哪种勾哪种；
// 默认只勾升级前唯一会用的那种（支付宝电脑网站支付、微信 Native），老站升级后行为不变。
type productDef struct {
	key    string // 产品键：写进 payments.extra.pay_product、回给前端的 pay_product
	cfgKey string // 插件配置里的开关键
	title  string // 中文名（报错、后台表单用）
	def    bool   // 没配过时是否算勾选
	legacy bool   // 是不是分产品之前唯一会用的那种
	help   string // 后台表单开关下面的说明：要在商户平台开通什么、要填哪几项
}

// switchField 产品开关在后台表单里的样子。开关存 "1"/"0"，与控制台插件配置弹窗一致。
func (d productDef) switchField() plugin.ConfigField {
	def := "0"
	if d.def {
		def = "1"
	}
	return plugin.ConfigField{Key: d.cfgKey, Label: "已签约：" + d.title, Type: plugin.FieldSwitch, Default: def, Help: d.help}
}

// enabledProducts 按配置算出勾选了哪些产品。
func enabledProducts(defs []productDef, cfg map[string]string) map[string]bool {
	out := make(map[string]bool, len(defs))
	for _, d := range defs {
		if plugin.SwitchOn(cfg, d.cfgKey, d.def) {
			out[d.key] = true
		}
	}
	return out
}

func findProduct(defs []productDef, key string) (productDef, bool) {
	for _, d := range defs {
		if d.key == key {
			return d, true
		}
	}
	return productDef{}, false
}

// sceneTitle 报错里说人话用。
func sceneTitle(scene string) string {
	switch scene {
	case plugin.ScenePC:
		return "电脑浏览器"
	case plugin.SceneMobile:
		return "手机浏览器"
	case plugin.SceneWechat:
		return "微信里"
	case plugin.SceneAlipay:
		return "支付宝里"
	}
	return scene
}

// pickProduct 按场景在勾选的产品里挑一个；挑不到给一句站长、客户都看得懂的话。
// skip 是这一次用不了的产品（例如老前端没带发起页地址，微信 JSAPI 没法做网页授权），跳过它往下挑。
func pickProduct(channel string, defs []productDef, prefs map[string][]string, cfg map[string]string, scene string, skip ...string) (productDef, error) {
	enabled := enabledProducts(defs, cfg)
	if len(enabled) == 0 {
		return productDef{}, fmt.Errorf("%s：后台插件配置里一个支付产品都没有勾选，请勾选已签约的产品", channel)
	}
	usable := make(map[string]bool, len(enabled))
	for k := range enabled {
		usable[k] = true
	}
	for _, k := range skip {
		delete(usable, k)
	}
	key := plugin.PickProduct(prefs[scene], usable)
	if key == "" {
		var on []string
		for _, d := range defs {
			if enabled[d.key] {
				on = append(on, d.title)
			}
		}
		return productDef{}, fmt.Errorf("%s：已勾选的产品（%s）都不能在%s使用，请换一台设备或换一种支付方式",
			channel, strings.Join(on, "、"), sceneTitle(scene))
	}
	d, _ := findProduct(defs, key)
	return d, nil
}

// productFor 结账页列支付方式时用：这个场景会用哪种产品；没有能用的返回空串和原因。
func productFor(channel string, defs []productDef, prefs map[string][]string, cfg map[string]string, scene string) (string, string) {
	d, err := pickProduct(channel, defs, prefs, cfg, scene)
	if err != nil {
		return "", err.Error()
	}
	return d.key, ""
}
