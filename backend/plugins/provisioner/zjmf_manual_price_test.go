package provisioner

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/plugins/provisioner/mfapi"
)

// newInProcZJMF 用 zjmf_catalog_test.go 的假 V10，但请求不走 TCP：直接交给假上游的 Handler
// （这个环境连不上测试自己起的 127.0.0.1 服务）。
func newInProcZJMF(srv *httptest.Server) *zjmfPlugin {
	p := newTestZJMF(srv)
	p.client = &mfapi.Client{Kind: mfapi.KindV10, BaseURL: srv.URL, Username: "buyer@test.local", Password: "tok32",
		Transport: handlerTransport{srv.Config.Handler}}
	return p
}

// 价格读不出、要手填的规格除了提示那句话，还在 UpstreamProduct.ManualPrice 里按规格 code 记一笔。
func TestZJMF_GetUpstreamProduct_ManualPriceMarked(t *testing.T) {
	srv, _ := newFakeV10CatalogOpts(t, fakeV10Opts{dropBW: true})
	up, err := newInProcZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	var bwCodes []string
	for _, sp := range up.Specs {
		if strings.HasPrefix(sp.Code, "bw") {
			bwCodes = append(bwCodes, sp.Code)
		}
	}
	if len(bwCodes) != 2 || len(up.ManualPrice) != 2 {
		t.Fatalf("两条线路的带宽都该标要手填：specs %v，标记 %v", bwCodes, up.ManualPrice)
	}
	for _, c := range bwCodes {
		if up.ManualPrice[c] != "上游算价结果里没有这一项" {
			t.Errorf("%s 的原因：%q", c, up.ManualPrice[c])
		}
	}
	// 给人看的提示照旧（与 TestZJMF_GetUpstreamProduct_LineWarningsNamedAndDeduped 的期望逐字一致）
	want := []string{
		"上游算价结果里没有「带宽（峰值带宽 线路）」这一项，它的单价需手填",
		"上游算价结果里没有「带宽（独享带宽 线路）」这一项，它的单价需手填",
	}
	if len(up.Warnings) != 2 || up.Warnings[0] != want[0] || up.Warnings[1] != want[1] {
		t.Errorf("告警 = %q, want %q", up.Warnings, want)
	}

	// 价格都拿全了：没有标记
	srv2, _ := newFakeV10CatalogOpts(t, fakeV10Opts{})
	up2, err := newInProcZJMF(srv2).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(up2.ManualPrice) != 0 {
		t.Errorf("价格齐全的商品不该有手填标记：%v", up2.ManualPrice)
	}
}
