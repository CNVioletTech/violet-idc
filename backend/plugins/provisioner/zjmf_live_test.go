//go:build zjmflive

package provisioner

// 真环境联调（只在显式加 -tags zjmflive 时编译）：
//
//	ZJMF_BASE_URL=http://localhost:8090 ZJMF_USERNAME=buyer@test.local ZJMF_TOKEN=... ZJMF_PRODUCT=1 \
//	  ZJMF_CONFIG_OPTIONS='{"cycle":"monthly"}' ZJMF_RENEW=1 ZJMF_TERMINATE=1 \
//	  go test -tags zjmflive -run TestZJMFLive -v -count=1 ./plugins/provisioner/
//
// 流程：商品目录 → 开通（余额支付）→ 轮询到 Active → 拉取信息 / 状态 →
// （可选）续费一个周期 → （可选）退订。对别人的上游联调时不要设 ZJMF_TERMINATE，
// 退订是退款申请，上游 cron 会真的删机。

import (
	"context"
	"os"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestZJMFLive(t *testing.T) {
	base, user, tok, product := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_PRODUCT")
	if base == "" || user == "" || tok == "" || product == "" {
		t.Skip("ZJMF_BASE_URL / ZJMF_USERNAME / ZJMF_TOKEN / ZJMF_PRODUCT 未设置")
	}
	ctx := context.Background()
	cfg := map[string]string{"base_url": base, "username": user, "api_token": tok, "downstream_url": os.Getenv("ZJMF_DOWNSTREAM_URL")}
	if os.Getenv("ZJMF_SUSPEND_PASSTHROUGH") == "1" {
		cfg["suspend_passthrough"] = "1"
	}
	p := (&zjmfPlugin{}).WithConfig(cfg).(*zjmfPlugin)
	step := func(name string, f func() error) {
		t.Logf("==> %s", name)
		if err := f(); err != nil {
			t.Fatalf("%s 失败: %v", name, err)
		}
	}

	step("商品目录", func() error {
		opts, err := p.Options(ctx, "upstream_product_id", nil)
		if err != nil {
			return err
		}
		for _, o := range opts {
			t.Logf("   商品 %s: %s", o.Value, o.Label)
		}
		return nil
	})

	no := "LIVE-" + time.Now().Format("20060102-150405")
	req := plugin.ProvisionRequest{
		TenantID:     1,
		InstanceNo:   no,
		BillingCycle: "monthly",
		Specs:        map[string]any{},
		Extra: map[string]any{
			"upstream_product_id": product,
			"config_options":      os.Getenv("ZJMF_CONFIG_OPTIONS"),
			"spec_map":            os.Getenv("ZJMF_SPEC_MAP"),
			"self_defined_field":  os.Getenv("ZJMF_SELF_DEFINED_FIELD"),
		},
	}
	var ext string
	step("开通 "+no, func() error {
		res, err := p.Provision(ctx, req)
		if err != nil {
			return err
		}
		ext = res.ExternalID
		t.Logf("   上游主机 id=%s status=%s access=%v", ext, res.Status, res.AccessInfo)
		return nil
	})
	step("再次开通（幂等）", func() error {
		res, err := p.Provision(ctx, req)
		if err != nil {
			return err
		}
		if res.ExternalID != ext {
			t.Fatalf("幂等失败：%s != %s", res.ExternalID, ext)
		}
		return nil
	})
	ref := plugin.ResourceRef{InstanceNo: no, ExternalID: ext}
	step("轮询到 Active", func() error {
		deadline := time.Now().Add(5 * time.Minute)
		for time.Now().Before(deadline) {
			done, info, err := p.ProvisionProgress(ctx, ref)
			if err != nil {
				return err
			}
			if done {
				t.Logf("   Active；info=%+v", info)
				return nil
			}
			time.Sleep(10 * time.Second)
		}
		t.Fatalf("5 分钟内未 Active")
		return nil
	})
	step("拉取信息 / 状态", func() error {
		info, err := p.Describe(ctx, ref)
		if err != nil {
			return err
		}
		access := plugin.NormalizeAccess(info.Access)
		t.Logf("   power=%s ip=%s ips=%v host=%s os=%s", info.PowerStatus, plugin.AccessString(access, plugin.AccessMainIP),
			plugin.AccessStrings(access, plugin.AccessIPs), plugin.AccessString(access, plugin.AccessHostname), info.OSName)
		st, err := p.QueryStatus(ctx, ref)
		if err != nil {
			return err
		}
		t.Logf("   status=%s metrics=%v", st.Status, st.Metrics)
		return nil
	})
	if os.Getenv("ZJMF_RENEW") == "1" {
		step("续费一个周期", func() error { return p.Renew(ctx, ref, "monthly", 1) })
		step("续费后状态", func() error {
			st, err := p.QueryStatus(ctx, ref)
			if err == nil {
				t.Logf("   metrics=%v", st.Metrics)
			}
			return err
		})
	}
	if cfg["suspend_passthrough"] == "1" {
		step("暂停/恢复透传", func() error {
			if err := p.Suspend(ctx, ref, "联调"); err != nil {
				return err
			}
			return p.Unsuspend(ctx, ref)
		})
	}
	if os.Getenv("ZJMF_TERMINATE") == "1" {
		step("退订", func() error { return p.Terminate(ctx, ref, "联调退订") })
		step("退订幂等", func() error { return p.Terminate(ctx, ref, "联调退订") })
	} else {
		t.Logf("未设 ZJMF_TERMINATE=1，上游主机 %s 留在上游，请人工处理", ext)
	}
}

// 从上游商品拉可选配置项（供本地商品建规格）。只读，不下单。
func TestZJMFSpecsLive(t *testing.T) {
	base, user, tok, product := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_PRODUCT")
	if base == "" || user == "" || tok == "" || product == "" {
		t.Skip("ZJMF_BASE_URL / ZJMF_USERNAME / ZJMF_TOKEN / ZJMF_PRODUCT 未设置")
	}
	p := (&zjmfPlugin{}).WithConfig(map[string]string{"base_url": base, "username": user, "api_token": tok}).(*zjmfPlugin)
	specs, err := p.ListProductSpecs(context.Background(), map[string]any{
		"upstream_product_id": product, "upstream_module": orDefault(os.Getenv("ZJMF_MODULE"), "mf_cloud"),
	})
	if err != nil {
		t.Fatalf("拉配置项: %v", err)
	}
	for _, s := range specs {
		if s.Type == "number" {
			t.Logf("  %-16s %-8s 数值 %v~%v %s 默认=%s", s.Code, s.Name, s.Min, s.Max, s.Unit, s.Default)
			continue
		}
		labels := make([]string, 0, 4)
		for _, o := range s.Options {
			if len(labels) < 4 {
				labels = append(labels, o.Label+"("+o.Value+")")
			}
		}
		t.Logf("  %-16s %-8s %d 项: %v", s.Code, s.Name, len(s.Options), labels)
	}
	if len(specs) == 0 {
		t.Fatal("上游没给出任何配置项")
	}
}

// 可重装镜像（只读）：验证走的是商品级接口而不是主机级
func TestZJMFOSImagesLive(t *testing.T) {
	base, user, tok, ext := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_EXTERNAL_ID")
	if base == "" || user == "" || tok == "" || ext == "" {
		t.Skip("ZJMF_BASE_URL / ZJMF_USERNAME / ZJMF_TOKEN / ZJMF_EXTERNAL_ID 未设置")
	}
	p := (&zjmfPlugin{}).WithConfig(map[string]string{"base_url": base, "username": user, "api_token": tok, "upstream_module": "mf_cloud"}).(*zjmfPlugin)
	imgs, err := p.ListOSImagesFor(context.Background(), plugin.ResourceRef{ExternalID: ext})
	if err != nil {
		t.Fatalf("取镜像: %v", err)
	}
	t.Logf("镜像数=%d 前三个=%v", len(imgs), imgs[:minInt2(len(imgs), 3)])
	if len(imgs) == 0 {
		t.Fatal("没取到镜像")
	}
}

func minInt2(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// 安全组全链路（会在上游建组/加规则，跑完自动清理）
func TestZJMFFirewallLive(t *testing.T) {
	base, user, tok, ext := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_EXTERNAL_ID")
	if base == "" || user == "" || tok == "" || ext == "" || os.Getenv("ZJMF_FIREWALL") != "1" {
		t.Skip("需要 ZJMF_* 与 ZJMF_FIREWALL=1（会在上游真的建安全组）")
	}
	ctx := context.Background()
	p := (&zjmfPlugin{}).WithConfig(map[string]string{"base_url": base, "username": user, "api_token": tok, "upstream_module": "mf_cloud"}).(*zjmfPlugin)
	ref := plugin.ResourceRef{InstanceNo: "LIVE-FW", ExternalID: ext}

	before, err := p.ListFirewallRules(ctx, ref)
	if err != nil {
		t.Fatalf("列规则: %v", err)
	}
	t.Logf("加规则前: %d 条", len(before))

	if err := p.AddFirewallRule(ctx, ref, plugin.FirewallRule{
		Type: "in", Proto: "tcp", DPort: "2222", Source: "1.2.3.4/32", Comment: "smart-live-test",
	}); err != nil {
		t.Fatalf("加规则: %v", err)
	}
	after, err := p.ListFirewallRules(ctx, ref)
	if err != nil {
		t.Fatalf("再列规则: %v", err)
	}
	t.Logf("加规则后: %d 条", len(after))
	var added plugin.FirewallRule
	for _, r := range after {
		if r.Comment == "smart-live-test" {
			added = r
		}
	}
	if added.Pos == 0 {
		t.Fatal("没找到刚加的规则")
	}
	t.Logf("新规则: id=%d %s %s 端口=%s 源=%s", added.Pos, added.Type, added.Proto, added.DPort, added.Source)
	if err := p.DeleteFirewallRule(ctx, ref, added.Pos); err != nil {
		t.Fatalf("删规则: %v", err)
	}
	final, _ := p.ListFirewallRules(ctx, ref)
	t.Logf("删规则后: %d 条", len(final))
}
