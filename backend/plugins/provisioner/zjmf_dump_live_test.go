//go:build zjmflive

package provisioner

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestZJMFSpecsDumpLive(t *testing.T) {
	base, user, tok, pid := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_PRODUCT")
	if base == "" || tok == "" {
		t.Skip("需要 ZJMF_* 环境变量")
	}
	p := &zjmfPlugin{cfgOverride: map[string]string{"base_url": base, "username": user, "api_token": tok}}
	specs, err := p.ListProductSpecs(context.Background(), map[string]any{"upstream_product_id": pid})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range specs {
		b, _ := json.Marshal(map[string]any{"code": s.Code, "type": s.Type, "min": s.Min, "max": s.Max, "step": s.Step, "opts": len(s.Options), "when": s.When, "up": s.UpstreamKey})
		t.Log(string(b))
	}
}
