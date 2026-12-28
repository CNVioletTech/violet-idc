package zjmfcompat

// 回推轮询走真库：开通失败推过以后，重试开好了要补推一次；过户走的机器不推。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/internal/globals"
)

// pushSink 假的下游（老财务口径，不用密钥对）：记下每台主机收到的 状态 + 是不是开通成功 + IP。
type pushSink struct {
	mu  sync.Mutex
	got map[string][]string
	url string
}

func newPushSink(t *testing.T) *pushSink {
	t.Setenv("APP_OEM_WEBHOOK_ALLOW_PRIVATE", "true")
	k := &pushSink{got: map[string][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		k.mu.Lock()
		id := r.Form.Get("id")
		k.got[id] = append(k.got[id], strings.TrimSpace(r.Form.Get("domainstatus")+" "+r.Form.Get("type")+" "+r.Form.Get("dedicatedip")))
		k.mu.Unlock()
		_, _ = w.Write([]byte(`{"status":200,"msg":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	k.url = srv.URL
	return k
}

// round 推一轮，返回这台主机这一轮收到的。
func (k *pushSink) round(id string) string {
	k.mu.Lock()
	n := len(k.got[id])
	k.mu.Unlock()
	PushOnce(context.Background())
	k.mu.Lock()
	defer k.mu.Unlock()
	return strings.Join(k.got[id][n:], " | ")
}

// host 一台经老财务面买的机器，上次推给下游的是 pushed。返回订单号（= 主机编号）和实例号。
func (k *pushSink) host(s *supplierFx, status int, hid, pushed string) (order, si int64) {
	order, si = s.host(status, "normal", `{}`)
	s.f.Exec(`UPDATE orders SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('zjmf', jsonb_build_object(
		'downstream', jsonb_build_object('downstream_url', $2::text, 'downstream_host_id', $3::text, 'downstream_token', 'tok', 'type', 'finance'),
		'pushed', $4::jsonb)) WHERE id = $1`, order, k.url, hid, pushed)
	return order, si
}

func TestPushOnce_FailedThenActive(t *testing.T) {
	s := newSupplier(t, "pushfail")
	k := newPushSink(t)
	hid := fmt.Sprintf("9%d", s.Tenant)
	_, si := k.host(s, 0, hid, `{}`)
	s.f.Exec(`INSERT INTO service_instance_hosts (service_instance_id, provision_status, main_ip) VALUES ($1, 'failed', '')
		ON CONFLICT (service_instance_id) DO UPDATE SET provision_status = 'failed', main_ip = ''`, si)
	for i, step := range []struct {
		do   string
		want string
	}{
		{"", "Failed create"},
		{"", ""},
		{`UPDATE service_instance_hosts SET provision_status = 'provisioning' WHERE service_instance_id = $1`, ""},
		{`UPDATE service_instances SET status = 1 WHERE id = $1`, "Active create"},
		{"", ""},
	} {
		if step.do != "" {
			s.f.Exec(step.do, si)
		}
		if got := k.round(hid); got != step.want {
			t.Fatalf("第 %d 步：下游应收到 %q，得到 %q", i+1, step.want, got)
		}
	}
}

// 过户走的机器：原代理商那边详情、IP、列表都没有它，新主人续费、换 IP 也不推；过户回来照常。
// 购物车的幂等探针仍说已开通，免得同一台下游主机又开一台。
func TestTransferredHostIsGone(t *testing.T) {
	s := newSupplier(t, "trgone")
	other := newSupplierOn(t, s.f, "trgone2")
	k := newPushSink(t)
	tok, hid := s.token(), fmt.Sprintf("8%d", s.Tenant)
	order, si := k.host(s, 1, hid, `{}`)
	s.f.Exec(`INSERT INTO service_instance_hosts (service_instance_id, provision_status, main_ip) VALUES ($1, 'active', '203.0.113.8')
		ON CONFLICT (service_instance_id) DO UPDATE SET provision_status = 'active', main_ip = '203.0.113.8'`, si)
	if got := k.round(hid); got != "Active create 203.0.113.8" {
		t.Fatalf("过户前应照常推，得到 %q", got)
	}
	reads := map[string]string{
		"详情": fmt.Sprintf("/console/v1/host/%d", order), "IP": fmt.Sprintf("/console/v1/host/%d/ip", order),
		"续费价": fmt.Sprintf("/console/v1/host/%d/renew", order), "机器页面": fmt.Sprintf("/console/v1/reidcsmart_common/host/%d/configoption", order),
		"老财务详情": fmt.Sprintf("/host/header?host_id=%d", order), "老财务续费价": fmt.Sprintf("/host/renewpage?hostid=%d", order),
	}
	listed := func() bool {
		r := s.call("GET", "/console/v1/host", tok, nil)
		return strings.Contains(r.Raw, fmt.Sprintf(`"id":%d,`, order)) && !strings.Contains(r.Raw, `"count":0`)
	}
	if r := s.call("GET", reads["IP"], tok, nil); !strings.Contains(r.Raw, "203.0.113.8") || !listed() {
		t.Fatalf("前置不成立：过户前应看得到 IP、列表里有：%s %v", r, listed())
	}

	s.f.Exec(`UPDATE service_instances SET tenant_id = $2, expires_at = expires_at + interval '1 month' WHERE id = $1`, si, other.Tenant)
	s.f.Exec(`UPDATE service_instance_hosts SET main_ip = '203.0.113.9' WHERE service_instance_id = $1`, si)
	for name, path := range reads {
		if r := s.call("GET", path, tok, nil); r.Status != 400 || r.Msg != "host_not_found" || strings.Contains(r.Raw, "203.0.113.") {
			t.Errorf("%s：过户后应回主机不存在：%s", name, r)
		}
	}
	if listed() {
		t.Error("过户后不该还在原代理商的主机列表里")
	}
	if got := k.round(hid); got != "" {
		t.Errorf("过户后不该再推，推了 %q", got)
	}
	if h, err := resolveHost(s.f.Ctx, s.Tenant, order); err != nil || !h.Transferred || h.mfStatus() != "Active" {
		t.Errorf("幂等探针还要认得它（已开通），得到 %+v %v", h, err)
	}

	s.f.Exec(`UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, s.Tenant)
	if r := s.call("GET", reads["详情"], tok, nil); r.Status != 200 || !listed() {
		t.Errorf("过户回来应照常：%s %v", r, listed())
	}
	// 过户期间到期时间和 IP 都变了：魔方收续费推送时不看 IP，所以续费推完要再推一次更新
	for i, want := range []string{"host_renew", "update_host", ""} {
		got, action := k.round(hid), ""
		_ = globals.DB.Pool.QueryRow(s.f.Ctx, `SELECT extra->'zjmf'->'pushed'->>'action' FROM orders WHERE id = $1`, order).Scan(&action)
		if (want == "") != (got == "") || (want != "" && (action != want || !strings.HasSuffix(got, "203.0.113.9"))) {
			t.Errorf("过户回来第 %d 轮应推 %q，推的是 %q（%q）", i+1, want, action, got)
		}
	}
}
