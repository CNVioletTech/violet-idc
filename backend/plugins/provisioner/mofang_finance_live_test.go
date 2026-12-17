//go:build financelive

package provisioner

// 老魔方财务真环境联调（只在显式加 -tags financelive 时编译）：
//
//	FINANCE_BASE_URL=https://www.example.com FINANCE_USERNAME=agent FINANCE_API_PASSWORD=... \
//	  FINANCE_PID=2 FINANCE_CYCLE=free FINANCE_CONFIGOPTION='{}' FINANCE_TERMINATE=1 \
//	  go test -tags financelive -run TestFinanceLive -v -count=1 ./plugins/provisioner/
//
// 老财务闭源，只能对着真实站点联调。**只用免费周期的商品**，绝不对真实供应商下单。
// 流程：商品目录 → 开通 → 轮询 → 拉取信息 / 状态 → （可选）退订。

import (
	"context"
	"errors"
	"github.com/bytedance/sonic"
	"os"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestFinanceLive(t *testing.T) {
	base, user, pw, pid := os.Getenv("FINANCE_BASE_URL"), os.Getenv("FINANCE_USERNAME"), os.Getenv("FINANCE_API_PASSWORD"), os.Getenv("FINANCE_PID")
	if base == "" || user == "" || pw == "" || pid == "" {
		t.Skip("FINANCE_BASE_URL / FINANCE_USERNAME / FINANCE_API_PASSWORD / FINANCE_PID 未设置")
	}
	ctx := context.Background()
	p := (&mofangFinancePlugin{}).WithConfig(map[string]string{
		"base_url": base, "username": user, "api_password": pw, "downstream_url": os.Getenv("FINANCE_DOWNSTREAM_URL"),
	}).(*mofangFinancePlugin)
	step := func(name string, f func() error) {
		t.Logf("==> %s", name)
		if err := f(); err != nil {
			t.Fatalf("%s 失败: %v", name, err)
		}
	}
	step("商品目录", func() error {
		opts, err := p.Options(ctx, "upstream_pid", nil)
		if err != nil {
			return err
		}
		for _, o := range opts {
			t.Logf("   商品 %s: %s", o.Value, o.Label)
		}
		return nil
	})
	no := "LIVE-" + time.Now().Format("20060102-150405")
	cycle := os.Getenv("FINANCE_CYCLE")
	if cycle == "" {
		cycle = "free"
	}
	req := plugin.ProvisionRequest{
		TenantID:     1,
		InstanceNo:   no,
		BillingCycle: "monthly",
		Specs:        map[string]any{},
		Extra: map[string]any{
			"upstream_pid": pid,
			"billingcycle": cycle,
			"configoption": os.Getenv("FINANCE_CONFIGOPTION"),
			"customfield":  os.Getenv("FINANCE_CUSTOMFIELD"),
			"host_prefix":  "sc-",
		},
	}
	var ext string
	// 附着模式：FINANCE_EXTERNAL_ID 指定已有的上游主机 id，跳过开通（不再花钱开一台），
	// 直接测后面的轮询/信息/变配/续费/退订
	if attach := os.Getenv("FINANCE_EXTERNAL_ID"); attach != "" {
		ext = attach
		t.Logf("附着到已有上游主机 %s，跳过开通", ext)
	} else {
		step("开通 "+no, func() error {
			res, err := p.Provision(ctx, req)
			if err != nil {
				return err
			}
			ext = res.ExternalID
			t.Logf("   上游主机 id=%s status=%s hostname=%v", ext, res.Status, res.AccessInfo[plugin.AccessHostname])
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
	}
	ref := plugin.ResourceRef{InstanceNo: no, ExternalID: ext}
	if os.Getenv("FINANCE_SKIP_POLL") == "1" {
		t.Logf("FINANCE_SKIP_POLL=1，跳过等待 Active")
	} else {
		step("轮询", func() error {
			deadline := time.Now().Add(5 * time.Minute)
			for time.Now().Before(deadline) {
				done, info, err := p.ProvisionProgress(ctx, ref)
				if err != nil {
					return err
				}
				if done {
					t.Logf("   Active；raw=%v", info.Raw)
					return nil
				}
				time.Sleep(10 * time.Second)
			}
			t.Fatalf("5 分钟内未 Active")
			return nil
		})
	}
	step("拉取信息 / 状态", func() error {
		info, err := p.Describe(ctx, ref)
		if err != nil {
			return err
		}
		access := plugin.NormalizeAccess(info.Access)
		t.Logf("   ip=%s ips=%v host=%s os=%s raw_keys=%d", plugin.AccessString(access, plugin.AccessMainIP),
			plugin.AccessStrings(access, plugin.AccessIPs), plugin.AccessString(access, plugin.AccessHostname), info.OSName, len(info.Raw))
		t.Logf("   登录: 用户=%s 端口=%v 密码长度=%d", plugin.AccessString(access, plugin.AccessUsername),
			access[plugin.AccessPort], len(plugin.AccessString(access, plugin.AccessPassword)))
		t.Logf("   规格: CPU=%d 内存=%dMB 磁盘=%dGB 节点=%s", info.CPU, info.MemoryMB, info.DiskGB, info.Node)
		if sp, ok := info.Raw["specs"].(map[string]string); ok {
			t.Logf("   配置项: %v", sp)
		}
		st, err := p.QueryStatus(ctx, ref)
		if err != nil {
			return err
		}
		t.Logf("   status=%s metrics=%v", st.Status, st.Metrics)
		return nil
	})
	// 变配：FINANCE_CHANGEPLAN 是新规格 JSON，FINANCE_SPEC_MAP 是「本地规格 → 上游配置项 id」
	// 例：FINANCE_CHANGEPLAN='{"memory_gb":"2802"}' FINANCE_SPEC_MAP='{"memory_gb":"1034"}'
	// （值是上游子项 id，会真的产生升级账单并从上游余额扣款）
	if cp := os.Getenv("FINANCE_CHANGEPLAN"); cp != "" {
		var newSpecs map[string]any
		if err := sonic.Unmarshal([]byte(cp), &newSpecs); err != nil {
			t.Fatalf("FINANCE_CHANGEPLAN 不是合法 JSON: %v", err)
		}
		params := map[string]any{"spec_map": os.Getenv("FINANCE_SPEC_MAP")}
		step("变配 "+cp, func() error { return p.ChangePlanWithParams(ctx, ref, newSpecs, params) })
		step("变配后状态", func() error {
			st, err := p.QueryStatus(ctx, ref)
			if err != nil {
				return err
			}
			t.Logf("   status=%s metrics=%v", st.Status, st.Metrics)
			return nil
		})
	}
	if os.Getenv("FINANCE_RENEW") == "1" {
		step("续费一个周期", func() error { return p.Renew(ctx, ref, orDefault(cycle, "monthly"), 1) })
		step("续费后状态", func() error {
			st, err := p.QueryStatus(ctx, ref)
			if err != nil {
				return err
			}
			t.Logf("   status=%s metrics=%v", st.Status, st.Metrics)
			return nil
		})
	}
	// 机器自助操作：电源/状态/VNC/改密（FINANCE_VMOPS=1；会真的关机再开机）
	if os.Getenv("FINANCE_METRICS") == "1" {
		step("监控曲线", func() error {
			pts, err := p.MetricsHistory(ctx, ref, plugin.TimeframeHour)
			if err != nil {
				return err
			}
			if len(pts) == 0 {
				return errors.New("没有取到监控点")
			}
			var full plugin.MetricPoint
			nCPU, nMem, nNet := 0, 0, 0
			for _, pt := range pts {
				if pt.CPU > 0 {
					nCPU++
				}
				if pt.MemTotal > 0 {
					nMem++
					full = pt
				}
				if pt.NetIn > 0 || pt.NetOut > 0 {
					nNet++
				}
			}
			t.Logf("   点数=%d（有CPU=%d 有内存=%d 有网络=%d）", len(pts), nCPU, nMem, nNet)
			t.Logf("   样例点: CPU=%.2f%% 内存=%d/%dMB 磁盘读写=%.2f/%.2f 网络进出=%.2f/%.2f",
				full.CPU, full.MemUsed, full.MemTotal, full.DiskRead, full.DiskWrite, full.NetIn, full.NetOut)
			return nil
		})
	}
	if os.Getenv("FINANCE_OSLIST") == "1" {
		step("可重装镜像", func() error {
			imgs, err := p.ListOSImagesFor(ctx, ref)
			if err != nil {
				return err
			}
			t.Logf("   镜像数=%d 前三个: %v", len(imgs), imgs[:minInt(len(imgs), 3)])
			return nil
		})
	}
	if os.Getenv("FINANCE_VMOPS") == "1" {
		step("电源状态", func() error {
			t.Logf("   当前电源=%s", p.powerState(ctx, ext))
			return nil
		})
		step("关机", func() error { return p.Power(ctx, ref, plugin.PowerStop) })
		step("等待关机生效", func() error {
			for i := 0; i < 20; i++ {
				time.Sleep(6 * time.Second)
				if st := p.powerState(ctx, ext); st == plugin.PowerOff {
					t.Logf("   已关机（%ds）", (i+1)*6)
					return nil
				}
			}
			return errors.New("2 分钟内没有变成关机")
		})
		step("开机", func() error { return p.Power(ctx, ref, plugin.PowerStart) })
		step("等待开机生效", func() error {
			for i := 0; i < 20; i++ {
				time.Sleep(6 * time.Second)
				if st := p.powerState(ctx, ext); st == plugin.PowerOn {
					t.Logf("   已开机（%ds）", (i+1)*6)
					return nil
				}
			}
			return errors.New("2 分钟内没有变成开机")
		})
		step("VNC 控制台", func() error {
			tg, err := p.ConsoleTarget(ctx, ref)
			if err != nil {
				return err
			}
			t.Logf("   ws=%s… 口令长度=%d", tg.URL[:minInt(len(tg.URL), 48)], len(tg.Password))
			return nil
		})
	}
	if os.Getenv("FINANCE_RESET_PASSWORD") == "1" {
		step("重置密码", func() error {
			pw, err := p.ResetPassword(ctx, ref)
			if err != nil {
				return err
			}
			t.Logf("   新密码长度=%d（不打印明文）", len(pw))
			return nil
		})
	}
	if os.Getenv("FINANCE_TERMINATE") == "1" {
		step("退订", func() error { return p.Terminate(ctx, ref, "联调退订") })
		step("退订幂等", func() error { return p.Terminate(ctx, ref, "联调退订") })
	} else {
		t.Logf("未设 FINANCE_TERMINATE=1，上游主机 %s 留在上游，请人工处理", ext)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
