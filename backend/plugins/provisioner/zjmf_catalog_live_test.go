//go:build zjmflive

package provisioner

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

// 真上游冒烟：ZJMF_BASE_URL / ZJMF_USERNAME / ZJMF_TOKEN / ZJMF_PRODUCT
func TestZJMF_GetUpstreamProduct_Live(t *testing.T) {
	base, user, tok, pid := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_PRODUCT")
	if base == "" || user == "" || tok == "" || pid == "" {
		t.Skip("需要 ZJMF_* 环境变量")
	}
	p := &zjmfPlugin{cfgOverride: map[string]string{"base_url": base, "username": user, "api_token": tok}}
	up, err := p.GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": pid})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(up, "", " ")
	t.Log(string(b))
}
