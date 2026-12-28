package vmops

// #127：重置密码可以指定新密码；重装可以先受理、后台做，做失败了操作记录里要看得到。
// 需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

const fuPwName = "fupwfake"

// fuPw 能指定密码、重装必失败的假渠道。
type fuPw struct{ fuTrafficBase }

var fuPwGot []string

func (*fuPw) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fuPwName, Type: plugin.TypeProvisioner, Title: "改密渠道", Version: "0"}
}
func (*fuPw) WithConfig(map[string]string) plugin.Plugin { return &fuPw{} }
func (*fuPw) ResetPassword(context.Context, plugin.ResourceRef) (string, error) {
	return "Random12345", nil
}
func (*fuPw) SetPassword(_ context.Context, _ plugin.ResourceRef, pw string) (string, error) {
	fuPwGot = append(fuPwGot, pw)
	return pw, nil
}
func (*fuPw) ListOSImages(context.Context) ([]plugin.OSImage, error) {
	return []plugin.OSImage{{ID: "9001", Name: "Debian-12-x64"}}, nil
}
func (*fuPw) Reinstall(context.Context, plugin.ResourceRef, string, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, errors.New("宿主机磁盘满了")
}

func init() { plugin.Register(&fuPw{}) }

func TestResetPasswordAndAsyncReinstall(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	tenantID, siID := pluginInstance(t, fuPwName, `{}`)
	r := vmEngine()
	g := r.Group("/api/v1/service-instances", ActionLog(entity.ActorUser))
	g.POST("/:id/reset-password", ResetPassword)
	g.POST("/:id/reinstall", Reinstall)
	base := fmt.Sprintf("/api/v1/service-instances/%d", siID)
	reset := func(body string) (float64, string) {
		m := callJSON(t, r, "POST", base+"/reset-password", tenantID, body)
		d, _ := m["data"].(map[string]any)
		pw, _ := d["password"].(string)
		return m["code"].(float64), pw
	}

	fuPwGot = nil
	if rc, pw := reset(`{"confirm":"RESET"}`); rc != float64(code.Success) || pw != "Random12345" || len(fuPwGot) != 0 {
		t.Errorf("不传密码照旧由渠道生成：%v %q %v", rc, pw, fuPwGot)
	}
	if rc, pw := reset(`{"confirm":"RESET","password":"Abcd12345"}`); rc != float64(code.Success) || pw != "Abcd12345" || len(fuPwGot) != 1 {
		t.Errorf("传了就用它：%v %q %v", rc, pw, fuPwGot)
	}
	if rc, _ := reset(`{"confirm":"RESET","password":"abc"}`); rc != float64(code.VMPasswordInvalid) || len(fuPwGot) != 1 {
		t.Errorf("不合规则不该发给渠道：%v %v", rc, fuPwGot)
	}

	m := callJSON(t, r, "POST", base+"/reinstall", tenantID, `{"image_id":"9001","confirm":"REINSTALL","async":true}`)
	if d, _ := m["data"].(map[string]any); d["accepted"] != true {
		t.Fatalf("应先受理：%v", m)
	}
	for i := 0; ; i++ {
		var okRows, errRows int
		var errText, extra string
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE result = 'ok'), count(*) FILTER (WHERE result <> 'ok'), COALESCE(max(error), '')
			FROM instance_action_logs WHERE service_instance_id = $1 AND action = 'reinstall'`, siID).Scan(&okRows, &errRows, &errText); err != nil {
			t.Fatal(err)
		}
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra->>'reinstall_failed', '') FROM service_instances WHERE id = $1`, siID).Scan(&extra)
		if okRows == 1 && errRows == 1 && errText != "" && extra == "true" {
			break
		}
		if i > 100 {
			t.Fatalf("受理记一条成功、后台失败再记一条：成功 %d 失败 %d %q，失败标记 %q", okRows, errRows, errText, extra)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
