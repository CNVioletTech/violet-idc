package provisioner

// #127：重置成客户指定的密码，5 个内置渠道都要按给的值下发；上游自己换了密码的，以上游回的为准。
// 假上游都在本机，不连任何真上游。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

const wantPw = "K0abCD12xyz"

func TestSetPasswordProxmox(t *testing.T) {
	srv, _, forms := newPVEConsoleServer(t, true)
	defer srv.Close()
	pw, err := newTestProxmox(srv.URL).SetPassword(context.Background(), plugin.ResourceRef{ExternalID: "pve1/105"}, wantPw)
	if err != nil || pw != wantPw {
		t.Fatalf("pw=%q err=%v", pw, err)
	}
	if f := formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/agent/set-user-password"); f.Get("password") != wantPw {
		t.Fatalf("发给渠道的参数不对：%v", f)
	}
}

func TestSetPasswordMofang(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{"PUT /v1/clouds/42/password": map[string]any{"taskid": 5}})
	ref := plugin.ResourceRef{ExternalID: "42"}
	pw, err := p.SetPassword(context.Background(), ref, wantPw)
	if err != nil || pw != wantPw || f.body["PUT /v1/clouds/42/password"]["password"] != wantPw {
		t.Fatalf("pw=%q err=%v body=%v", pw, err, f.body)
	}
	// 没有小写字母：魔方云不收，本地就拒，不能发过去
	n := len(f.calls)
	if _, err := p.SetPassword(context.Background(), ref, "K0ABCD12XYZ"); !errors.Is(err, plugin.ErrPasswordPolicy) {
		t.Fatalf("不合魔方云规则的密码应回 ErrPasswordPolicy，得到 %v", err)
	}
	if len(f.calls) != n {
		t.Fatalf("不合规的密码不该发给渠道：%v", f.calls[n:])
	}
}

func TestSetPasswordPvecloud(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	res, err := p.Provision(context.Background(), pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	pw, err := p.SetPassword(context.Background(), plugin.ResourceRef{InstanceNo: "INS1", ExternalID: res.ExternalID}, wantPw)
	if err != nil || pw != wantPw || f.lastBody("POST /api/v1/instances/inst-1/reset-password")["password"] != wantPw {
		t.Fatalf("pw=%q err=%v", pw, err)
	}
}

// 魔方两代上游：V10 `reset_password`，老财务 `provision/default func=crack_pass`。
func TestSetPasswordZjmfAndFinance(t *testing.T) {
	var upstreamPw string
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		form := fzForm(r)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth", "/zjmf_api_login":
			_, _ = w.Write([]byte(`{"status":200,"msg":"ok","jwt":"J1","data":{"jwt":"J1"}}`))
		case "/console/v1/remf_cloud/77/reset_password":
			got = append(got, "v10:"+form.Get("password"))
			_, _ = w.Write([]byte(`{"status":200,"data":{"password":"` + upstreamPw + `"}}`))
		case "/provision/default":
			got = append(got, form.Get("func")+":"+form.Get("password"))
			_, _ = w.Write([]byte(`{"status":200}`))
		default:
			t.Errorf("没想到的请求 %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	ref := plugin.ResourceRef{ExternalID: "77"}

	cfg := zjmfTestConfig(srv.URL, false)
	cfg["upstream_module"] = "mf_cloud"
	z := (&zjmfPlugin{}).WithConfig(cfg).(*zjmfPlugin)
	if pw, err := z.SetPassword(context.Background(), ref, wantPw); err != nil || pw != wantPw {
		t.Fatalf("v10: pw=%q err=%v", pw, err)
	}
	upstreamPw = "UpstreamOwn1" // 上游没用我们给的，自己生成了一个
	if pw, err := z.SetPassword(context.Background(), ref, wantPw); err != nil || pw != upstreamPw {
		t.Fatalf("上游换了密码应以上游为准：pw=%q err=%v", pw, err)
	}
	fin := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)
	if pw, err := fin.SetPassword(context.Background(), ref, wantPw); err != nil || pw != wantPw {
		t.Fatalf("老财务: pw=%q err=%v", pw, err)
	}
	if want := "v10:" + wantPw + ",v10:" + wantPw + ",crack_pass:" + wantPw; strings.Join(got, ",") != want {
		t.Fatalf("发给上游的是 %v", got)
	}
}
