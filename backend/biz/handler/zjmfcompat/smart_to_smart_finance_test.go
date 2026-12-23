package zjmfcompat

// Smart 对接 Smart（老财务接口）：进货侧用真的 mofang_finance 插件，供货侧用真路由真库，中间走真 HTTP。
// 每跑一遍要真登录两次，供货侧按 IP 限登录（先 5 次、之后 5 秒 1 次）：-count 超过 2 会撞上 429，不是串单。
// 进货侧一次只放一单进购物车、加购后按位置结算；供货侧占位让路。两边各自测过，这里测连起来。

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/dsid"
	"Printf/backend_template/pkg/plugin"
	_ "Printf/backend_template/plugins/provisioner"

	"github.com/cloudwego/hertz/pkg/app/server"
)

func TestSmartToSmart_FinanceProvision(t *testing.T) {
	s := newSupplier(t, "s2s")
	money := s.wallet()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	h := server.New(server.WithListener(ln))
	Register(h)
	go func() { _ = h.Run() }()
	defer func() { _ = h.Close() }()
	time.Sleep(200 * time.Millisecond)

	base, ok := plugin.Get("mofang_finance")
	if !ok {
		t.Fatal("没注册 mofang_finance")
	}
	// 两个地址写法 = 两个不同的下游站用同一把密钥，进货侧的排队互相看不见，只能靠供货侧占位
	site := func(host string) plugin.ProvisionerPlugin {
		return base.(plugin.Configurable).WithConfig(map[string]string{
			"base_url": fmt.Sprintf("http://%s:%d/zjmf", host, port), "username": s.KeyID, "api_password": s.KeyValue,
		}).(plugin.ProvisionerPlugin)
	}
	sites := []plugin.ProvisionerPlugin{site("127.0.0.1"), site("localhost")}

	type unit struct {
		no, spec, price string
		product         int64
		p               plugin.ProvisionerPlugin
		res             *plugin.ProvisionResult
		err             error
	}
	var us []*unit
	for i := 0; i < 6; i++ {
		u := &unit{no: fmt.Sprintf("S2S%s%d", s.f.Sfx, i), spec: fmt.Sprintf("配置%d", i), price: fmt.Sprintf("%d.00", 10*(i+1)), p: sites[i%2]}
		u.product = s.f.Product("manual", nil, u.price)
		s.f.SelectSpec(u.product, "node", u.spec)
		us = append(us, u)
	}
	req := func(u *unit) plugin.ProvisionRequest {
		return plugin.ProvisionRequest{InstanceNo: u.no, TenantID: 1, BillingCycle: "monthly",
			Extra: map[string]any{"upstream_pid": u.product, "configoption": fmt.Sprintf(`{"node":%q}`, u.spec), "custom_fields": map[string]any{"label": u.spec}}}
	}
	run := func() {
		var wg sync.WaitGroup
		for _, u := range us {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(s.f.Ctx, 60*time.Second)
				defer cancel()
				u.res, u.err = u.p.Provision(ctx, req(u))
			}()
		}
		wg.Wait()
	}
	run()
	first := map[string]string{}
	for i, u := range us {
		if u.err != nil {
			t.Errorf("第 %d 台没开成: %v", i, u.err)
			continue
		}
		first[u.no] = u.res.ExternalID
		var product int64
		var node, host string
		var status int16
		var amountOK bool
		if err := globals.DB.Pool.QueryRow(s.f.Ctx, `
			SELECT i.product_id, o.status, o.payable_amount = $3::numeric, COALESCE(o.extra->'zjmf'->'config_options'->>'node', ''),
			       COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_host_id', '')
			  FROM orders o JOIN order_items i ON i.order_id = o.id WHERE o.id = $1::bigint AND o.tenant_id = $2`,
			u.res.ExternalID, s.Tenant, u.price).Scan(&product, &status, &amountOK, &node, &host); err != nil {
			t.Errorf("第 %d 台在供货侧没有订单 %s: %v", i, u.res.ExternalID, err)
			continue
		}
		if product != u.product || node != u.spec || !amountOK || status != orderPaid || host != fmt.Sprint(dsid.HostID(u.no)) {
			t.Errorf("第 %d 台串了：商品 %d/%d 配置 %q/%q 金额对 %v 状态 %d 下游主机 %s", i, product, u.product, node, u.spec, amountOK, status, host)
		}
	}
	if got := money(); got != "790 / 6 / 6" { // 1000 - (10+…+60)
		t.Errorf("余额 / 订单 / 已付 = %s，应为 790 / 6 / 6", got)
	}

	run() // 结果没落回来、整批重试：认出原来那台，不再下单扣款
	for i, u := range us {
		if u.err != nil || u.res.ExternalID != first[u.no] {
			t.Errorf("第 %d 台重试应认回 %s：%+v %v", i, first[u.no], u.res, u.err)
		}
	}
	if got := money(); !strings.HasPrefix(got, "790 / 6") {
		t.Errorf("重试又扣了钱：%s", got)
	}
}
