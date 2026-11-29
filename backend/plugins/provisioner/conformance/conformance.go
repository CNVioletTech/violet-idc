// Package conformance 是 provisioner 插件的一致性测试套件。
//
// 对接一个新的虚拟化系统时，用一台假服务（httptest）或真环境（-tags=live）
// 把插件喂给 Run，它会按 docs/provisioner-onboarding.md 的 L0 要求逐条检查：
//
//   - Manifest 类型正确、Configurable 返回独立副本
//   - Provision 幂等（同一 InstanceNo 两次 → 同一 ExternalID）
//   - 返回的 AccessInfo 经 NormalizeAccess 后有规范键（至少 main_ip 或 username 之一，缺失只告警）
//   - QueryStatus / Describe（若实现）能对开通出的资源工作
//   - Suspend → Unsuspend → Terminate 不报错；Terminate 第二次调用也不报错（幂等）
//
// 它不替代插件自己的细粒度单测，只保证"接进平台后管理端/用户端不会点出一片报错"。
package conformance

import (
	"context"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// Options 控制哪些检查可跳过（渠道确实做不到时显式声明，而不是让测试红着）。
type Options struct {
	// SkipLifecycle 假服务没实现 suspend/terminate 时跳过生命周期段
	SkipLifecycle bool
	// SkipTerminateIdempotent 渠道对已删资源的 Terminate 会报错（不推荐，但先如实标出）
	SkipTerminateIdempotent bool
	// RequireMainIP 要求开通结果或 Describe 里必须有 main_ip（PVE 这类靠 cloud-init 的可不要求）
	RequireMainIP bool
}

// Run 执行全部检查。p 必须是已带配置的插件实例（WithConfig 之后的）。
func Run(t *testing.T, p plugin.ProvisionerPlugin, req plugin.ProvisionRequest, opt Options) {
	t.Helper()
	ctx := context.Background()

	m := p.Manifest()
	if m.Type != plugin.TypeProvisioner {
		t.Fatalf("Manifest.Type = %q, want %q", m.Type, plugin.TypeProvisioner)
	}
	if m.Name == "" || m.Title == "" {
		t.Fatalf("Manifest 缺 Name/Title: %+v", m)
	}
	if c, ok := p.(plugin.Configurable); ok {
		a := c.WithConfig(map[string]string{"x": "1"})
		b := c.WithConfig(map[string]string{"x": "2"})
		if a == b {
			t.Fatalf("WithConfig 必须返回独立副本（两次返回了同一个实例）")
		}
		if a == plugin.Plugin(p) {
			t.Fatalf("WithConfig 不能返回接收者自身")
		}
	} else {
		t.Errorf("插件未实现 Configurable：无法配置多接入点（provisioner_endpoints）")
	}

	if req.InstanceNo == "" {
		req.InstanceNo = "CONFORMANCE-1"
	}
	first, err := p.Provision(ctx, req)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if first == nil || first.ExternalID == "" {
		t.Fatalf("Provision 必须返回非空 ExternalID，got %+v", first)
	}
	second, err := p.Provision(ctx, req)
	if err != nil {
		t.Fatalf("Provision 第二次（幂等）: %v", err)
	}
	if second.ExternalID != first.ExternalID {
		t.Fatalf("Provision 不幂等：同一 InstanceNo 两次得到 %q 与 %q", first.ExternalID, second.ExternalID)
	}

	access := plugin.NormalizeAccess(first.AccessInfo)
	ref := plugin.ResourceRef{InstanceNo: req.InstanceNo, ExternalID: first.ExternalID}
	if d, ok := p.(plugin.InstanceDescriber); ok {
		info, err := d.Describe(ctx, ref)
		if err != nil {
			t.Errorf("Describe: %v", err)
		} else if info == nil {
			t.Errorf("Describe 返回 nil")
		} else {
			if info.PowerStatus == "" {
				t.Errorf("Describe.PowerStatus 为空（至少给 unknown）")
			}
			for k, v := range plugin.NormalizeAccess(info.Access) {
				if _, has := access[k]; !has {
					access[k] = v
				}
			}
		}
	} else {
		t.Logf("提示：未实现 InstanceDescriber，管理端「拉取信息」不可用")
	}
	mainIP := plugin.AccessString(access, plugin.AccessMainIP)
	user := plugin.AccessString(access, plugin.AccessUsername)
	if mainIP == "" && user == "" {
		t.Errorf("开通结果/Describe 都没有 main_ip 或 username 规范键，实例详情将无登录信息可展示；原始键: %v", keys(first.AccessInfo))
	}
	if opt.RequireMainIP && mainIP == "" {
		t.Errorf("要求 main_ip 但缺失")
	}
	if pw, ok := first.AccessInfo[plugin.AccessPassword]; ok {
		if s, _ := pw.(string); s == "" {
			t.Errorf("password 键存在但为空串（要么不给这个键，要么给明文，平台负责加密）")
		}
	}

	if st, err := p.QueryStatus(ctx, ref); err != nil {
		t.Errorf("QueryStatus: %v", err)
	} else if st == nil || st.Status == "" {
		t.Errorf("QueryStatus 必须返回非空 Status")
	}

	if opt.SkipLifecycle {
		return
	}
	if err := p.Suspend(ctx, ref, "conformance"); err != nil {
		t.Errorf("Suspend: %v", err)
	}
	if err := p.Unsuspend(ctx, ref); err != nil {
		t.Errorf("Unsuspend: %v", err)
	}
	if err := p.Terminate(ctx, ref, "conformance"); err != nil {
		t.Errorf("Terminate: %v", err)
	}
	if !opt.SkipTerminateIdempotent {
		if err := p.Terminate(ctx, ref, "conformance-again"); err != nil {
			t.Errorf("Terminate 第二次应幂等（退订重试会打到已删资源上）: %v", err)
		}
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
