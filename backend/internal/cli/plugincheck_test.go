package cli

import (
	"testing"

	"Printf/backend_template/pkg/extplugin/extplugintest"
)

func TestPluginCheck(t *testing.T) {
	_, srv := extplugintest.New("s3cret")
	defer srv.Close()
	if rc := PluginCheck(srv.URL, "s3cret", true, map[string]string{"merchant_id": "m1"}); rc != 0 {
		t.Fatalf("合规插件应全部通过，rc=%d", rc)
	}
	if rc := PluginCheck(srv.URL, "wrong", false, nil); rc == 0 {
		t.Fatal("密钥不对应失败")
	}
}
