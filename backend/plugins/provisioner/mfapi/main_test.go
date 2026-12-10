package mfapi

import (
	"os"
	"testing"

	"Printf/backend_template/pkg/netguard"
)

// TestMain 本包的用例用 httptest 在 127.0.0.1 上起假上游。插件的传输层在拨号阶段拦内网地址
// （netguard.PluginTransport），测试环境和 test-env 脚本一样放行（APP_PLUGIN_ALLOW_PRIVATE_URL=true）；
// 外面显式设了这个变量就照外面的。拦截本身的用例用 t.Setenv 把它关掉再测（plugins/provisioner/dialguard_test.go）。
func TestMain(m *testing.M) {
	if _, set := os.LookupEnv(netguard.AllowPrivatePluginURLEnv); !set {
		_ = os.Setenv(netguard.AllowPrivatePluginURLEnv, "true")
	}
	os.Exit(m.Run())
}
