package provisioner

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// newUpstreamServer 模拟上游 smart 的开放供货 API（验 HMAC：ts+method+path+body）。
func newUpstreamServer(t *testing.T, secret string) (*httptest.Server, *[]string) {
	t.Helper()
	calls := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Timestamp")
		nonce := r.Header.Get("X-Nonce")
		if n := len(nonce); n < 16 || n > 64 {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"success":false,"message":"invalid nonce"}`))
			return
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts))
		mac.Write([]byte(nonce))
		mac.Write([]byte(r.Method))
		mac.Write([]byte(r.URL.Path))
		mac.Write([]byte(r.URL.RawQuery))
		mac.Write(raw)
		if r.Header.Get("X-Api-Sign") != hex.EncodeToString(mac.Sum(nil)) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"success":false,"message":"signature mismatch"}`))
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		ok := func(data any) {
			resp, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": data})
			_, _ = w.Write(resp)
		}
		switch {
		case r.URL.Path == "/api/open/v1/orders" && r.Method == http.MethodPost:
			// 上游下单直接回 order_id，插件按它精确定位，不再"取最新一条"
			ok(map[string]any{"order_id": 901, "order_no": "UP2026"})
		case r.URL.Path == "/api/open/v1/orders" && r.Method == http.MethodGet:
			ok(map[string]any{"list": []any{map[string]any{"id": 901, "order_no": "UP2026"}}})
		case strings.HasSuffix(r.URL.Path, "/pay"):
			ok(map[string]any{"pay_status": "paid"})
		case r.URL.Path == "/api/open/v1/instances" && r.Method == http.MethodGet:
			// 第一条是别人的实例：插件必须按 order_id 挑中 501，而不是拿最新一条
			ok(map[string]any{"list": []any{
				map[string]any{"id": 777, "name": "someone-else", "order_id": 900, "status": 1},
				map[string]any{"id": 501, "name": "up-inst", "order_id": 901, "status": 1},
			}})
		case r.URL.Path == "/api/open/v1/instances/501" && r.Method == http.MethodGet:
			// 与本平台开放 API GET /instances/:id 的真实返回一致：到期时间的键是 expire_at
			ok(map[string]any{"id": 501, "status": 2, "expire_at": "2026-09-17 00:00:00"})
		case r.URL.Path == "/api/open/v1/instances/501" && r.Method == http.MethodDelete:
			ok(nil)
		case r.URL.Path == "/api/open/v1/instances/501/upgrade":
			ok(map[string]any{"order_id": 902})
		case r.URL.Path == "/api/open/v1/orders/902/pay":
			ok(map[string]any{"pay_status": "paid"})
		case r.URL.Path == "/api/open/v1/instances/501/renew" && r.Method == http.MethodPost:
			// 续费只下单不扣款：插件得拿 order_id 自己去付
			calls = append(calls, "BODY "+string(raw))
			ok(map[string]any{"order_id": 903, "order_no": "UP2027", "payable_amount": "30.00"})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"success":false,"message":"no route"}`))
		}
	}))
	return srv, &calls
}

func newTestUpstream(baseURL string) *upstreamPlugin {
	return &upstreamPlugin{cfgOverride: map[string]string{
		"base_url":   baseURL,
		"api_key":    "ak-1",
		"api_secret": "up-secret",
	}}
}

func TestUpstreamProvisionFlow(t *testing.T) {
	srv, calls := newUpstreamServer(t, "up-secret")
	defer srv.Close()
	p := newTestUpstream(srv.URL)

	res, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "SI-UP-1",
		Specs:      map[string]any{"cpu": 2, "memory_gb": 4},
		Extra:      map[string]any{"upstream_product_id": "7", "billing_type": "2", "billing_cycle": "1"},
	})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if res.ExternalID != "501" || res.AccessInfo["upstream_order_id"] != int64(901) {
		t.Fatalf("结果错误: %+v", res)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{
		"POST /api/open/v1/orders",
		"POST /api/open/v1/orders/901/pay",
		"GET /api/open/v1/instances",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少调用 %s:\n%s", want, joined)
		}
	}

	// 缺上游商品配置 → 明确报错
	if _, err := p.Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "x"}); err == nil {
		t.Fatalf("缺 upstream_product_id 应报错")
	}
}

func TestUpstreamLifecycle(t *testing.T) {
	srv, calls := newUpstreamServer(t, "up-secret")
	defer srv.Close()
	p := newTestUpstream(srv.URL)
	ref := plugin.ResourceRef{InstanceNo: "SI-UP-1", ExternalID: "501"}

	// Suspend/Unsuspend 是 no-op（计费独立），不应产生上游调用
	if err := p.Suspend(context.Background(), ref, "overdue"); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if err := p.Unsuspend(context.Background(), ref); err != nil {
		t.Fatalf("Unsuspend: %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("no-op 动词不应调上游: %v", *calls)
	}

	// 升配：上游升配订单 + 余额支付
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"cpu": 4}); err != nil {
		t.Fatalf("ChangePlan: %v", err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "POST /api/open/v1/instances/501/upgrade") ||
		!strings.Contains(joined, "POST /api/open/v1/orders/902/pay") {
		t.Fatalf("升配链路缺失:\n%s", joined)
	}

	// 状态映射：上游 status=2 → suspended
	st, err := p.QueryStatus(context.Background(), ref)
	if err != nil || st.Status != "suspended" {
		t.Fatalf("QueryStatus: %v %+v", err, st)
	}
	// 上游到期时间：读开放 API 真实的键 expire_at（以前读 expires_at，对着真实上游永远是空）
	if got := st.Metrics["upstream_expires_at"]; got != "2026-09-17 00:00:00" {
		t.Fatalf("应读到上游到期时间（键 expire_at），得到 %v", got)
	}
	if got := upstreamExpireAt(map[string]any{"expires_at": "2026-01-01 00:00:00"}); got != "2026-01-01 00:00:00" {
		t.Fatalf("老键 expires_at 应兼容，得到 %q", got)
	}

	// 退订 → 上游 DELETE
	if err := p.Terminate(context.Background(), ref, "expired"); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "DELETE /api/open/v1/instances/501") {
		t.Fatalf("Terminate 未调上游退订")
	}

	// 密钥不对 → 验签失败
	bad := newTestUpstream(srv.URL)
	bad.cfgOverride["api_secret"] = "wrong"
	if _, err := bad.QueryStatus(context.Background(), ref); err == nil {
		t.Fatalf("错误密钥应验签失败")
	}
}

func TestWithConfigIsolation(t *testing.T) {
	// 两个接入点绑定不同配置的副本必须互不影响、也不影响全局单例
	srvA, callsA := newUpstreamServer(t, "secret-A")
	defer srvA.Close()
	srvB, callsB := newUpstreamServer(t, "secret-B")
	defer srvB.Close()

	base := &upstreamPlugin{}
	pa := base.WithConfig(map[string]string{
		"base_url": srvA.URL, "api_key": "ka", "api_secret": "secret-A",
	}).(plugin.ProvisionerPlugin)
	pb := base.WithConfig(map[string]string{
		"base_url": srvB.URL, "api_key": "kb", "api_secret": "secret-B",
	}).(plugin.ProvisionerPlugin)

	ref := plugin.ResourceRef{InstanceNo: "SI-1", ExternalID: "501"}
	if _, err := pa.QueryStatus(context.Background(), ref); err != nil {
		t.Fatalf("endpoint A: %v", err)
	}
	if _, err := pb.QueryStatus(context.Background(), ref); err != nil {
		t.Fatalf("endpoint B: %v", err)
	}
	if len(*callsA) != 1 || len(*callsB) != 1 {
		t.Fatalf("各接入点应只打到自己的目标: A=%d B=%d", len(*callsA), len(*callsB))
	}
	// 基座实例（无 override）配置为空 → 报未配置，而不是串到 A/B
	if _, err := base.QueryStatus(context.Background(), ref); err == nil {
		t.Fatalf("全局未配置时应报错")
	}
}

// 本地续费要同步到上游：按月数换算期数（上游只认实例自己的周期），下单后余额支付。
func TestUpstreamRenew(t *testing.T) {
	srv, calls := newUpstreamServer(t, "up-secret")
	defer srv.Close()
	p := newTestUpstream(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "501"}
	ctx := context.Background()

	// 上游按季付预付费，本地续了 1 年 → 上游续 4 个季度
	prepaidQuarterly := map[string]any{"billing_type": "1", "billing_cycle": "2"}
	if err := p.RenewWithParams(ctx, ref, "annually", 1, prepaidQuarterly); err != nil {
		t.Fatalf("续费失败: %v", err)
	}
	got := strings.Join(*calls, " | ")
	if !strings.Contains(got, `"periods":4`) || !strings.Contains(got, `"billing_cycle":2`) {
		t.Errorf("本地一年应换算成上游 4 个季度: %s", got)
	}
	if !strings.Contains(got, "POST /api/open/v1/orders/903/pay") {
		t.Errorf("续费订单要用余额付掉: %s", got)
	}

	// 除不尽向上取整：本地 1 个月、上游季付 → 续 1 个季度（宁可多续，不能比本地先到期）
	*calls = nil
	if err := p.RenewWithParams(ctx, ref, "monthly", 1, prepaidQuarterly); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(*calls, " | "); !strings.Contains(got, `"periods":1`) {
		t.Errorf("除不尽应向上取整: %s", got)
	}

	// 后付费（也是默认值）不续
	*calls = nil
	if err := p.RenewWithParams(ctx, ref, "monthly", 3, nil); err != nil || len(*calls) != 0 {
		t.Errorf("后付费不该调上游: err=%v calls=%v", err, *calls)
	}

	// 本地按小时之类换算不成月数的：报错交人工，而不是随便续一期
	if err := p.RenewWithParams(ctx, ref, "hourly", 1, prepaidQuarterly); err == nil {
		t.Error("换算不了月数的本地周期应报错")
	}
	if err := p.RenewWithParams(ctx, ref, "monthly", 1, map[string]any{"billing_type": "1", "billing_cycle": "5"}); err == nil {
		t.Error("上游按小时计费时应报错")
	}

	// 通过接口断言确认派发层能认出它
	var _ plugin.RenewerWithParams = p
}
