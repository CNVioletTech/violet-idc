//go:build financelive

package provisioner

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

// 真老财务只读冒烟：FINANCE_BASE_URL / FINANCE_USERNAME / FINANCE_API_PASSWORD / FINANCE_PID
func TestMofangFinance_GetUpstreamProduct_Live(t *testing.T) {
	base, user, pw, pid := os.Getenv("FINANCE_BASE_URL"), os.Getenv("FINANCE_USERNAME"), os.Getenv("FINANCE_API_PASSWORD"), os.Getenv("FINANCE_PID")
	if base == "" || user == "" || pw == "" || pid == "" {
		t.Skip("需要 FINANCE_* 环境变量")
	}
	p := &mofangFinancePlugin{cfgOverride: map[string]string{"base_url": base, "username": user, "api_password": pw}}
	up, err := p.GetUpstreamProduct(context.Background(), map[string]any{"upstream_pid": pid})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(up, "", " ")
	t.Log(string(b))
}
