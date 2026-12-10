package app

import (
	"context"
	"regexp"
	"strings"

	"Printf/backend_template/internal/globals"
)

// mpVerifyName 微信公众号校验文件名：MP_verify_<字母数字>.txt，文件内容就是中间那串。
var mpVerifyName = regexp.MustCompile(`^MP_verify_([A-Za-z0-9]{1,64})\.txt$`)

// wechatMPVerifyFile 公众号配「网页授权域名」时要求放在域名根目录下的校验文件（微信 JSAPI 支付要用）。
//
// 后台微信支付插件配置里填了 mp_verify_file（文件名原样），访问 https://域名/<那个文件名> 就回它的内容；
// 只认这一个名字，别的一律当不存在。
func wechatMPVerifyFile(_ context.Context, name string) (string, bool) {
	if globals.PluginManager == nil {
		return "", false
	}
	m := mpVerifyName.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	if strings.TrimSpace(globals.PluginManager.Config("wechat")["mp_verify_file"]) != name {
		return "", false
	}
	return m[1], true
}
