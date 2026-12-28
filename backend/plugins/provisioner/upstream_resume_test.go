package provisioner

// 通用上游开通下单以后出错，带上订单号交给平台；重试只按订单号查回、不重新下单（2.6.3.1 A2）。
// 假上游在进程内（httptest），不连任何真实上游。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// resumeUpstream 假上游：payFail 时付款报错；instReady 为 false 时实例列表里没有这一单；付款成功后实例出现。
type resumeUpstream struct {
	mu        sync.Mutex
	payFail   bool
	instReady bool
	orders    int
	pays      int
}

func (u *resumeUpstream) handler(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	ok := func(data any) {
		resp, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": data})
		_, _ = w.Write(resp)
	}
	switch {
	case r.URL.Path == "/api/open/v1/orders" && r.Method == http.MethodPost:
		u.orders++
		ok(map[string]any{"order_id": 901, "order_no": "UP2026"})
	case r.URL.Path == "/api/open/v1/orders/901/pay":
		u.pays++
		if u.payFail {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":400,"success":false,"message":"余额不足"}`))
			return
		}
		u.instReady = true
		ok(map[string]any{"pay_status": "paid"})
	case r.URL.Path == "/api/open/v1/instances" && r.Method == http.MethodGet:
		list := []any{map[string]any{"id": 777, "name": "someone-else", "order_id": 900, "status": 1}}
		if u.instReady {
			list = append(list, map[string]any{"id": 501, "name": "up-inst", "order_id": 901, "status": 1})
		}
		ok(map[string]any{"list": list})
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"success":false,"message":"no route"}`))
	}
}

func provisionReq() plugin.ProvisionRequest {
	return plugin.ProvisionRequest{InstanceNo: "SI-UP-R", Specs: map[string]any{"cpu": 2},
		Extra: map[string]any{"upstream_product_id": "7"}}
}

func TestUpstreamProvisionErrorCarriesOrderRef(t *testing.T) {
	u := &resumeUpstream{payFail: true}
	srv := httptest.NewServer(http.HandlerFunc(u.handler))
	defer srv.Close()
	p := newTestUpstream(srv.URL)

	// 付款失败：带上订单号，不是待人工（平台照常退避，重试时只查回、对同一张订单再付）
	_, err := p.Provision(context.Background(), provisionReq())
	var refErr *plugin.ProvisionRefError
	if !errors.As(err, &refErr) || anyToFloat(refErr.Ref["upstream_order_id"]) != 901 || errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("付款失败应带上订单号、不转待人工，得到 %v", err)
	}

	// 付款成功但回读不到这一单：上游还在建，带上订单号接着等，不转待人工
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/open/v1/orders/901/pay" {
			resp, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": map[string]any{"pay_status": "paid"}})
			_, _ = w.Write(resp)
			return
		}
		u.mu.Lock()
		u.instReady = false
		u.mu.Unlock()
		u.handler(w, r)
	}))
	defer srv2.Close()
	_, err = newTestUpstream(srv2.URL).Provision(context.Background(), provisionReq())
	if !errors.As(err, &refErr) || anyToFloat(refErr.Ref["upstream_order_id"]) != 901 || refErr.Ref["paid"] != true ||
		!errors.Is(err, plugin.ErrProvisionPending) || errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("付款后回读不到应带上订单号和「已付款」接着等，得到 %v", err)
	}
}

func TestUpstreamResumeProvision(t *testing.T) {
	ref := map[string]any{"upstream_order_id": float64(901)} // 从任务 result 里读回来是 float64

	t.Run("已开出来：直接查回，不下单不付款", func(t *testing.T) {
		u := &resumeUpstream{instReady: true}
		srv := httptest.NewServer(http.HandlerFunc(u.handler))
		defer srv.Close()
		res, err := newTestUpstream(srv.URL).ResumeProvision(context.Background(), provisionReq(), ref)
		if err != nil || res.ExternalID != "501" {
			t.Fatalf("应查回实例 501，得到 %+v %v", res, err)
		}
		if u.orders != 0 || u.pays != 0 {
			t.Fatalf("查回不应下单 / 付款：下单 %d 次、付款 %d 次", u.orders, u.pays)
		}
	})

	t.Run("上次付款没成：对同一张订单再付一次，不重新下单", func(t *testing.T) {
		u := &resumeUpstream{}
		srv := httptest.NewServer(http.HandlerFunc(u.handler))
		defer srv.Close()
		res, err := newTestUpstream(srv.URL).ResumeProvision(context.Background(), provisionReq(), ref)
		if err != nil || res.ExternalID != "501" {
			t.Fatalf("付完应查回实例 501，得到 %+v %v", res, err)
		}
		if u.orders != 0 || u.pays != 1 {
			t.Fatalf("应只对原订单付 1 次、不下新单：下单 %d 次、付款 %d 次", u.orders, u.pays)
		}
	})

	t.Run("付不了也查不到：转待人工", func(t *testing.T) {
		u := &resumeUpstream{payFail: true}
		srv := httptest.NewServer(http.HandlerFunc(u.handler))
		defer srv.Close()
		_, err := newTestUpstream(srv.URL).ResumeProvision(context.Background(), provisionReq(), ref)
		if !errors.Is(err, plugin.ErrNeedsManual) || u.orders != 0 {
			t.Fatalf("应转待人工、不下新单，得到 %v（下单 %d 次）", err, u.orders)
		}
	})

	t.Run("凭据里没有订单号：转待人工", func(t *testing.T) {
		_, err := newTestUpstream("http://upstream.example.com").ResumeProvision(context.Background(), provisionReq(), map[string]any{})
		if !errors.Is(err, plugin.ErrNeedsManual) {
			t.Fatalf("应转待人工，得到 %v", err)
		}
	})
}

// orderUpstream 带订单详情的假上游（R2i）：GET /orders/901 回 status / service_instance_id；实例只能按 id 查详情，
// 列表里故意没有它（列表只看第一页，大代理商的这一台可能不在第一页）。
type orderUpstream struct {
	mu         sync.Mutex
	status     int   // 0 待支付 / 1 已支付 / 2 已取消 / 3 已退款 / 4 已关闭
	instanceID int64 // 订单开出来的实例；0 = 还没开出来
	pays       int
	orders     int
}

func (u *orderUpstream) handler(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	ok := func(data any) {
		resp, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": data})
		_, _ = w.Write(resp)
	}
	switch {
	case r.URL.Path == "/api/open/v1/orders" && r.Method == http.MethodPost:
		u.orders++
		ok(map[string]any{"order_id": 901})
	case r.URL.Path == "/api/open/v1/orders/901" && r.Method == http.MethodGet:
		ok(map[string]any{"id": 901, "status": u.status, "service_instance_id": u.instanceID})
	case r.URL.Path == "/api/open/v1/orders/901/pay":
		u.pays++
		if u.status != 0 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":110010,"success":false,"message":"订单状态不允许支付"}`))
			return
		}
		u.status, u.instanceID = 1, 501
		ok(map[string]any{"pay_status": "paid"})
	case r.URL.Path == "/api/open/v1/instances/501" && r.Method == http.MethodGet && u.instanceID == 501:
		ok(map[string]any{"id": 501, "name": "up-inst", "order_id": 901, "status": 1})
	case r.URL.Path == "/api/open/v1/instances" && r.Method == http.MethodGet:
		ok(map[string]any{"list": []any{map[string]any{"id": 777, "name": "someone-else", "order_id": 900, "status": 1}}})
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"success":false,"message":"no route"}`))
	}
}

// R2i：按订单号查回时先看订单本身。订单已取消 / 已关闭（超时没付自动关）/ 已退款：上游不会再开出机器，直接转待人工并写明原因，
// 不再一次次去付、去查；已付的按订单上的实例 id 精确查，不靠实例列表第一页。
func TestUpstreamResumeByOrderStatus(t *testing.T) {
	ref := map[string]any{"upstream_order_id": float64(901)}
	for _, c := range []struct {
		status int
		word   string
	}{{2, "已取消"}, {3, "已退款"}, {4, "已关闭"}} {
		u := &orderUpstream{status: c.status}
		srv := httptest.NewServer(http.HandlerFunc(u.handler))
		_, err := newTestUpstream(srv.URL).ResumeProvision(context.Background(), provisionReq(), ref)
		srv.Close()
		if !errors.Is(err, plugin.ErrNeedsManual) || !strings.Contains(err.Error(), c.word) || u.pays != 0 || u.orders != 0 {
			t.Errorf("订单%s：应直接转待人工并写明「%s」、不付款不下单，得到 %v（付款 %d 次、下单 %d 次）", c.word, c.word, err, u.pays, u.orders)
		}
	}

	t.Run("已付款：按订单上的实例 id 精确查回", func(t *testing.T) {
		u := &orderUpstream{status: 1, instanceID: 501}
		srv := httptest.NewServer(http.HandlerFunc(u.handler))
		defer srv.Close()
		res, err := newTestUpstream(srv.URL).ResumeProvision(context.Background(), provisionReq(), ref)
		if err != nil || res.ExternalID != "501" || u.pays != 0 {
			t.Fatalf("应查回实例 501、不再付款，得到 %+v %v（付款 %d 次）", res, err, u.pays)
		}
	})

	t.Run("待支付：对同一张订单再付一次，付完查回", func(t *testing.T) {
		u := &orderUpstream{status: 0}
		srv := httptest.NewServer(http.HandlerFunc(u.handler))
		defer srv.Close()
		res, err := newTestUpstream(srv.URL).ResumeProvision(context.Background(), provisionReq(), ref)
		if err != nil || res.ExternalID != "501" || u.pays != 1 || u.orders != 0 {
			t.Fatalf("应只对原订单付 1 次、查回 501，得到 %+v %v（付款 %d 次、下单 %d 次）", res, err, u.pays, u.orders)
		}
	})
}

// 上游是排队开通的：付完款机器还没建出来的接着等，不转待人工、不重付、不重下单；上游那边开好了本站才算开好（#127）。
func TestUpstreamWaitsForAsyncUpstream(t *testing.T) {
	ctx := context.Background()
	serve := func(h http.HandlerFunc) *upstreamPlugin {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return newTestUpstream(srv.URL)
	}
	pending := func(t *testing.T, err error) {
		t.Helper()
		var refErr *plugin.ProvisionRefError
		if !errors.Is(err, plugin.ErrProvisionPending) || errors.Is(err, plugin.ErrNeedsManual) || !errors.As(err, &refErr) ||
			refErr.Ref["paid"] != true || anyToFloat(refErr.Ref["upstream_order_id"]) != 901 {
			t.Fatalf("应接着等、带上订单号和「已付款」，得到 %v", err)
		}
	}
	paidRef := map[string]any{"upstream_order_id": float64(901), "paid": true}

	t.Run("订单已付、还没有实例", func(t *testing.T) {
		u := &orderUpstream{status: 1}
		_, err := serve(u.handler).ResumeProvision(ctx, provisionReq(), map[string]any{"upstream_order_id": float64(901)})
		pending(t, err)
		if u.pays != 0 || u.orders != 0 {
			t.Fatalf("不该再付款、再下单：付款 %d 次、下单 %d 次", u.pays, u.orders)
		}
	})
	t.Run("老版本上游没有订单详情：知道付过款就不再付", func(t *testing.T) {
		u := &resumeUpstream{payFail: true}
		_, err := serve(u.handler).ResumeProvision(ctx, provisionReq(), paidRef)
		pending(t, err)
		if u.pays != 0 {
			t.Fatalf("不该再付款，付了 %d 次", u.pays)
		}
	})
	t.Run("上游余额不够、一直没付成：转待人工", func(t *testing.T) {
		u := &orderUpstream{status: 0}
		_, err := serve(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/pay") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":400,"success":false,"message":"余额不足"}`))
				return
			}
			u.handler(w, r)
		}).ResumeProvision(ctx, provisionReq(), map[string]any{"upstream_order_id": float64(901)})
		if !errors.Is(err, plugin.ErrNeedsManual) || errors.Is(err, plugin.ErrProvisionPending) {
			t.Fatalf("没付成的不能当成在等，得到 %v", err)
		}
	})
	t.Run("等的时候上游把订单退了：转待人工", func(t *testing.T) {
		_, err := serve((&orderUpstream{status: 3}).handler).ResumeProvision(ctx, provisionReq(), paidRef)
		if !errors.Is(err, plugin.ErrNeedsManual) || !strings.Contains(err.Error(), "已退款") {
			t.Fatalf("应转待人工，得到 %v", err)
		}
	})

	// 实例有了以后：上游状态 → 本站这一步怎么算
	inst := func(status any, code int) *upstreamPlugin {
		return serve(func(w http.ResponseWriter, r *http.Request) {
			if code != http.StatusOK || strings.HasSuffix(r.URL.Path, "/host") {
				if code == http.StatusOK {
					code = http.StatusNotFound
				}
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"code":1,"success":false,"message":"x"}`))
				return
			}
			d := map[string]any{"id": 501, "order_id": 901, "name": "up-inst", "service_instance_id": 501}
			if status != nil {
				d["status"] = status
			}
			if r.URL.Path == "/api/open/v1/orders/901" {
				d["status"] = 1
			}
			raw, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": d})
			_, _ = w.Write(raw)
		})
	}
	for _, c := range []struct {
		name   string
		status any
		want   string
	}{{"待开通", 0, "provisioning"}, {"运行中", 1, "running"}, {"没有这个键", nil, "running"}} {
		res, err := inst(c.status, 200).ResumeProvision(ctx, provisionReq(), paidRef)
		if err != nil || res.ExternalID != "501" || res.Status != c.want {
			t.Errorf("上游%s：开通结果应是 %s，得到 %+v %v", c.name, c.want, res, err)
		}
	}
	ref := plugin.ResourceRef{ExternalID: "501"}
	for _, c := range []struct {
		name   string
		status any
		code   int
		done   bool
		fails  bool
	}{
		{"待开通", 0, 200, false, false}, {"运行中", 1, 200, true, false}, {"没有这个键", nil, 200, true, false},
		{"已退订", 4, 200, false, true}, {"网关报错", 1, 502, false, false}, {"太频繁", 1, 429, false, false}, {"没有这台", 1, 404, false, true},
	} {
		done, info, err := inst(c.status, c.code).ProvisionProgress(ctx, ref)
		if done != c.done || (err != nil) != c.fails || (c.done && info == nil) {
			t.Errorf("%s：done=%v info=%v err=%v", c.name, done, info, err)
		}
	}
}
